#!/bin/sh
set -eu

case "${1:---plan}" in
  --plan)
    cat <<'PLAN'
Gitea Plus installation plan (no changes made):
  1. Run Go tests and build a CGO-disabled binary.
  2. Create the gitea-plus system account and private state/config directories.
  3. Install the binary and systemd unit, without starting either service.
  4. Preserve any existing configuration and secrets.
This does not modify Gitea, its templates, or the reverse proxy.
Run --apply as root only after reviewing the code and deployment instructions.
PLAN
    ;;
  --apply)
    if [ "$(id -u)" -ne 0 ]; then
      echo "Run --apply as root." >&2
      exit 1
    fi
    go test ./...
    temp_binary="$(mktemp)"
    trap 'rm -f "$temp_binary"' EXIT HUP INT TERM
    CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$temp_binary" ./cmd/gitea-plus
    if [ -e /usr/local/bin/gitea-plus ] && ! cmp -s "$temp_binary" /usr/local/bin/gitea-plus; then
      echo "Different installed binary detected; follow the documented manual upgrade procedure." >&2
      exit 1
    fi
    if [ -e /etc/systemd/system/gitea-plus.service ] && ! cmp -s contrib/gitea-plus.service /etc/systemd/system/gitea-plus.service; then
      echo "Different installed service detected; review it before upgrading." >&2
      exit 1
    fi
    if ! id gitea-plus >/dev/null 2>&1; then
      useradd --system --user-group --home-dir /var/lib/gitea-plus --shell /usr/bin/nologin gitea-plus
    fi
    if [ ! -d /var/lib/gitea-plus ]; then
      install -d -m 0700 -o gitea-plus -g gitea-plus /var/lib/gitea-plus
    fi
    if [ ! -d /etc/gitea-plus ]; then
      install -d -m 0750 -o root -g gitea-plus /etc/gitea-plus
    fi
    if [ ! -d /etc/gitea-plus/secrets ]; then
      install -d -m 0750 -o root -g gitea-plus /etc/gitea-plus/secrets
    fi
    if [ ! -e /etc/gitea-plus/config.toml ]; then
      install -m 0640 -o root -g gitea-plus config.example.toml /etc/gitea-plus/config.toml
    fi
    if [ ! -e /usr/local/bin/gitea-plus ]; then
      install -m 0755 -o root -g root "$temp_binary" /usr/local/bin/gitea-plus
    fi
    if [ ! -e /etc/systemd/system/gitea-plus.service ]; then
      install -m 0644 -o root -g root contrib/gitea-plus.service /etc/systemd/system/gitea-plus.service
    fi
    systemctl daemon-reload
    echo "Installed but not started. Configure secrets, OAuth, and ingress manually."
    ;;
  *)
    echo "Usage: ./install.sh [--plan|--apply]" >&2
    exit 2
    ;;
esac
