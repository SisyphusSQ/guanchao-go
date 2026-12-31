#!/bin/sh
# 在仓库外单独的空目录准备一个 Go 消费工程，再在同一目录断网运行。
set -eu
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GIT_TERMINAL_PROMPT=0
unset GOOS GOARCH
module=github.com/SisyphusSQ/guanchao-go/v2

case "${1:-}" in
  prepare)
    rev=${2:?expected a full commit hash}
    if [ -n "$(ls -A)" ]; then
      echo 'prepare requires an empty directory' >&2
      exit 2
    fi
    go mod init example.org/market-client
    go mod edit -go=1.25.0
    # 从公开仓库按完整提交解析，保留 Go 默认模块校验。不使用本地源码。
    if ! GOPROXY=direct go mod download -json "$module@$rev" > resolution.json; then
      jq -r .Error resolution.json >&2
      exit 1
    fi
    jq -e --arg module "$module" --arg rev "$rev" '
      if .Path != $module or .Origin.Hash != $rev or (.Sum and .GoModSum | not) then
        error("commit or module checksums not confirmed")
      else . end |
      {Path, Version, Sum, GoModSum, commit: .Origin.Hash}
    ' resolution.json
    version=$(jq -er .Version resolution.json)
    src=$(jq -er .Dir resolution.json)
    go mod edit -require="$module@$version"
    cp "$src"/examples/customdaily/*.go .
    mkdir reliability subscription tradinghours
    cp "$src"/examples/subscription/*.go subscription/
    cp "$src"/examples/tradinghours/*.go tradinghours/
    cp "$src"/examples/reliability/*_test.go reliability/
    go mod tidy
    go mod download all
    ;;
  run)
    test -f resolution.json || { echo 'prepare the consumer first' >&2; exit 2; }
    export GOPROXY=off GONOPROXY=none
    go version
    go env -json GOOS GOARCH CGO_ENABLED GOWORK GOTOOLCHAIN
    go mod verify
    go list -mod=readonly -m -json all > modules.json
    jq -es --slurpfile source resolution.json '
      if any(.[]; .Replace) then error("unexpected module replacement") else
        map(select(.Path == $source[0].Path)) | .[0] | {Path, Version, Sum, GoModSum} |
        if . == ($source[0] | {Path, Version, Sum, GoModSum}) then .
        else error("selected module or checksums changed") end
      end
    ' modules.json
    go test -mod=readonly -count=1 -v . ./reliability ./subscription ./tradinghours
    go test -mod=readonly -run '^$' -bench '^BenchmarkCapacity$' -benchtime=1x -count=3 ./reliability
    # 内置推送的握手地址不可由应用覆盖。直接运行同一下载模块内的 TLS 回环测试。
    go test -mod=readonly -count=1 -v "$module/subscription"
    go build -mod=readonly -buildvcs=false -trimpath -o client .
    go version -m ./client
    mkdir empty
    (cd empty && env -i HOME="$PWD" ../client) > output.log
    cat output.log
    for expected in '2024-04-01 12.30 CNY' '2024-04-02 12.50 CNY' 'partial 2024-04-03' 'empty true' 'minute unsupported' 'stop canceled'; do
      grep -Fq "$expected" output.log || { echo "missing: $expected" >&2; exit 1; }
    done
    test -z "$(ls -A empty)"
    ;;
  *) echo "usage: $0 prepare COMMIT | run" >&2; exit 2 ;;
esac
