#!/bin/sh
# 只输出本地 HEAD 的范围、计数与待人工检查的路径。可选参数为上次审查的提交。
set -eu
cd "$(dirname "$0")/.."
export LC_ALL=C GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none CGO_ENABLED=0
ref=$(git rev-parse --verify HEAD)
echo "commit $ref"
git rev-parse "$ref^{tree}"
if [ "$#" -gt 0 ]; then
    base=$(git rev-parse --verify --end-of-options "$1^{commit}")
    git diff --name-status "$base" "$ref" --
fi

# 名称筛查不会读取或打印匹配行。扩展名白名单只用于提示，不能据此判定内容安全。
git ls-tree -r --name-only "$ref" | awk '
    !/\.(go|md|mod|sum|csv|sh)$/ && !/^(LICENSE|NOTICE|\.gitignore)$/ {print "review file", $0}
    END {print "tracked files", NR}'
review_matches() {
    printf '%s\n' "$1"
    git grep --name-only -I -i -E -e "$2" "$ref" -- || [ "$?" -eq 1 ]
}
review_matches 'Review credentials and URL parameters' \
    'BEGIN ([A-Z0-9 ]+ )?PRIVATE KEY|gh[pousr]_[[:alnum:]]{12,}|github_pat_[[:alnum:]_]{20,}|AKIA[A-Z0-9]{16}|(bearer|basic)[[:space:]]+[[:alnum:]+/_=-]{10,}|(api[_-]?key|token|secret|password|cookie|signature|authorization)[[:space:]]*[:=][[:space:]]*[^[:space:]]{5,}|://[^/[:space:]]+@'
review_matches 'Review URLs, embedded content and generated files' \
    'https?://|!\[|<img |;base64,|^//go:(generate|embed)|^// Code generated'

# Git 对象用于文件筛查，Go 必须从当前目录解析。不要把未提交代码纳入本次证据。
if ! git diff --quiet "$ref" -- || [ -n "$(git ls-files --others -- '*.go' 'go.mod' 'go.sum')" ]; then
    echo 'Module graph not checked: checkout differs from HEAD.' >&2
    exit 1
fi
go version
go env GOOS GOARCH
# 不输出本地替换路径、模块代理地址或底层错误正文。
graph=$(go list -mod=readonly -m -f '{{if not .Main}}{{if .Indirect}}indirect{{else}}direct{{end}}{{if .Replace}} replaced{{end}}{{end}}' all 2>/dev/null) || {
    echo 'Module list unavailable offline. Inspect the candidate module files locally.' >&2
    exit 1
}
printf '%s\n' "$graph" | awk '
    $1=="direct" {d++} $1=="indirect" {i++} $2=="replaced" {r++}
    END {print "direct", d+0, "indirect", i+0, "replaced", r+0}'
packages=$(go list -mod=readonly -deps -test -f '{{if .Standard}}standard{{else if .Module}}{{if not .Module.Main}}external{{end}}{{end}}' ./... 2>/dev/null) || {
    echo 'Package inventory unavailable offline. Inspect the selected target locally.' >&2
    exit 1
}
printf '%s\n' "$packages" | awk '
    $1=="standard" {s++} $1=="external" {e++}
    END {print "standard packages incl. tests", s+0, "external packages", e+0}'
echo 'Inventory only. Review every change, license, sample, log and artifact before publication.'
