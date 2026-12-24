#!/bin/sh
set -e
cd "$(dirname "$0")"
case "$(uname -m)" in
  x86_64) bin=deckmon-agent-amd64 ;;
  aarch64|arm64) bin=deckmon-agent-arm64 ;;
  armv7l|armv6l) bin=deckmon-agent-armv7 ;;
  *) bin=deckmon-agent ;;
esac
if [ ! -f "$bin" ]; then
  command -v go >/dev/null || { echo "install go first, or copy $bin here" >&2; exit 1; }
  CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$bin" .
fi
if [ "$1" = "--user" ]; then
  install -Dm755 "$bin" "$HOME/.local/bin/deckmon-agent"
  install -Dm644 deckmon-agent-user.service "$HOME/.config/systemd/user/deckmon-agent.service"
  systemctl --user daemon-reload
  systemctl --user enable deckmon-agent
  systemctl --user restart deckmon-agent
else
  install -m 755 "$bin" /usr/local/bin/deckmon-agent
  install -m 644 deckmon-agent.service /etc/systemd/system/deckmon-agent.service
  systemctl daemon-reload
  systemctl enable deckmon-agent
  systemctl restart deckmon-agent
fi
echo "deckmon-agent is running. allow TCP 47801 in your firewall."
