#!/bin/sh
# 仅用于一次性 Linux 验收机。只在新网络命名空间启用回环，降权后执行开发验证。
set -eu
export GOENV=off GOWORK=off GOTOOLCHAIN=local
case "$(uname -s)/$(uname -m)/$(go env GOHOSTARCH)" in
  Linux/x86_64/amd64|Linux/aarch64/arm64) ;;
  *) echo 'unexpected host architecture' >&2; exit 1 ;;
esac
if [ "$(id -u)" = 0 ]; then
  echo 'run as an unprivileged runner' >&2
  exit 1
fi
exec sudo -n unshare --net -- /bin/sh -eu -c '
  ip link set dev lo up
  echo "isolated Linux network namespace"
  ip -brief link show
  uid=$1 gid=$2
  shift 2
  exec setpriv --reuid "$uid" --regid "$gid" --clear-groups --no-new-privs \
    /usr/bin/env -i "$@"
' sh "$(id -u)" "$(id -g)" \
  "PATH=$PATH" "HOME=$HOME" "GOMODCACHE=$(go env GOMODCACHE)" "GOCACHE=$(go env GOCACHE)" \
  GOENV=off GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none "$@"
