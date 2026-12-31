#!/bin/sh
# 在开发机验证工作副本。只有 prepare 阶段允许下载依赖。
set -eu
cd "$(dirname "$0")/.."
export GOWORK=off GOTOOLCHAIN=local
unset GOOS GOARCH

case "${1:-pure}" in
  prepare)
    go version
    # 预取整个构建列表供离线消费测试使用。额外的间接校验值仅写到临时副本。
    prep=$(mktemp -d)
    cleanup_prepare() {
      for file in "$prep/go.mod" "$prep/go.sum"; do
        if [ -f "$file" ]; then unlink "$file"; fi
      done
      rmdir "$prep"
    }
    trap cleanup_prepare EXIT
    cp go.mod go.sum "$prep/"
    (cd "$prep" && go mod download all)
    exit 0
    ;;
  pure|race) ;;
  *) echo "usage: $0 [prepare|pure|race]" >&2; exit 2 ;;
esac

export GOPROXY=off GONOPROXY=none
os=$(go env GOHOSTOS)
arch=$(go env GOHOSTARCH)
if [ "$os" = darwin ]; then
  # 禁止出站 IP 连接，保留本机回环以便离线 HTTP 契约测试。
  profile='(version 1) (allow default) (deny network-outbound (remote ip "*:*")) (allow network-outbound (remote ip "localhost:*"))'
  run_go() { /usr/bin/sandbox-exec -p "$profile" go "$@"; }
  echo 'network: Darwin process sandbox, loopback allowed'
else
  run_go() { go "$@"; }
  echo 'network: module downloads disabled, provide an isolated network for process-level isolation'
fi
uname -srm
run_go version
run_go env -json GOWORK GOTOOLCHAIN GOHOSTOS GOHOSTARCH

if [ "${1:-pure}" = race ]; then
  echo "race: native $os/$arch, CGO_ENABLED=1"
  export CGO_ENABLED=1
  run_go test -race -mod=readonly -count=1 ./...
  exit 0
fi

export CGO_ENABLED=0
echo "pure: native $os/$arch, CGO_ENABLED=0"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  printf 'gofmt required:\n%s\n' "$unformatted" >&2
  exit 1
fi

run_go mod verify
# 打印选版与模块声明的 Go 下限，不打印本地替换路径。
run_go list -mod=readonly -m -f '{{.Path}}{{if .Version}} {{.Version}}{{end}}{{if .GoVersion}} go {{.GoVersion}}{{end}}{{if .Replace}} => [replaced]{{end}}' all
run_go list -mod=readonly -deps -test ./... >/dev/null
run_go vet -mod=readonly ./...
run_go build -mod=readonly ./...
# 根包 TestExternalConsumer 会编译并执行仓库外的独立消费者。
run_go test -mod=readonly -count=1 ./...

sdk=$PWD
tmp=$(mktemp -d)
cleanup() {
  for file in "$tmp/main.go" "$tmp/go.mod" "$tmp/go.sum" "$tmp/consumer"; do
    if [ -f "$file" ]; then unlink "$file"; fi
  done
  rmdir "$tmp"
}
trap cleanup EXIT
cp examples/consumer/main.go go.sum "$tmp/"
(
  cd "$tmp"
  run_go mod init example.org/consumer
  run_go mod edit -require=github.com/SisyphusSQ/guanchao-go/v2@v2.0.0 \
    "-replace=github.com/SisyphusSQ/guanchao-go/v2=$sdk"
  run_go mod download all
  # 保留模块解析结果，避免在正常输出中打印本机绝对路径。
  run_go list -m -f '{{.Path}}{{if .Version}} {{.Version}}{{end}}{{if .Replace}} => [local]{{end}}' all
)
for target in darwin/arm64 linux/amd64 linux/arm64; do
  if [ "$target" = "$os/$arch" ]; then continue; fi
  echo "compile only: $target, CGO_ENABLED=0"
  export GOOS=${target%/*} GOARCH=${target#*/}
  run_go build -mod=readonly ./...
  (cd "$tmp" && run_go build -mod=readonly -o consumer .)
done
