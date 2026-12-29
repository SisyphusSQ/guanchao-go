#!/bin/sh
# 对当前提交按公开包导出 API。可选第二参数指定上一个导出目录。
set -eu
umask 077
export LC_ALL=C CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none GOFLAGS=-mod=readonly
unset GOOS GOARCH
cd "$(dirname "$0")/.."

if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
    echo 'usage: api-baseline.sh /new/directory [/previous/directory]' >&2
    exit 2
fi
out=$1
old=${2:-}
case "$out/" in
    "$PWD/"*) echo 'Keep export data outside the repository.' >&2; exit 2 ;;
    /*) ;;
    *) echo 'Use an absolute output path.' >&2; exit 2 ;;
esac
if [ -n "$old" ] && [ ! -s "$old/packages" ]; then
    echo 'Previous package list not found.' >&2
    exit 2
fi
if ! git diff --quiet HEAD -- '*.go' go.mod go.sum || [ -n "$(git ls-files --others -- '*.go' 'go.mod' 'go.sum')" ]; then
    echo 'Commit or isolate local Go changes before recording the API.' >&2
    exit 1
fi
tool=$(command -v apidiff)
mkdir "$out"
git rev-parse HEAD >"$out/commit"
go version >"$out/tools"
go version -m "$tool" >>"$out/tools"
go list -f '{{if and .GoFiles (ne .Name "main")}}{{.ImportPath}}{{end}}' ./... >"$out/all"
grep -Ev '/internal(/|$)|^$' "$out/all" | sort >"$out/packages"
test -s "$out/packages"
mkdir "$out/export"
while IFS= read -r pkg; do
    key=$(printf '%s' "$pkg" | tr / @)
    "$tool" -w "$out/export/$key.api" "$pkg"
done <"$out/packages"
wc -l "$out/packages"

if [ -n "$old" ]; then
    # 新增和移除的包单列，共有包逐一比较。工具运行成功仍需审阅报告。
    comm -23 "$old/packages" "$out/packages" >"$out/removed"
    comm -13 "$old/packages" "$out/packages" >"$out/added"
    comm -12 "$old/packages" "$out/packages" >"$out/common"
    while IFS= read -r pkg; do
        key=$(printf '%s' "$pkg" | tr / @)
        change=$("$tool" "$old/export/$key.api" "$out/export/$key.api")
        if [ -n "$change" ]; then
            printf '%s\n%s\n' "$pkg" "$change"
        fi
    done <"$out/common" >"$out/changes"
    wc -l "$out/removed" "$out/added" "$out/changes"
fi
