#!/bin/sh
# One login agent. All scheduling lives in clash-route.
set -eu
name=local.clash-route
agent="$HOME/Library/LaunchAgents/$name.plist"
bin="$HOME/.local/bin/clash-route"
log="$HOME/Library/Logs/clash-route.log"
domain="gui/$(id -u)"
mkdir -p "$HOME/.local/bin" "$HOME/Library/LaunchAgents" "$HOME/Library/Logs"
go build -trimpath -o "$bin" .
if launchctl print "$domain/$name" >/dev/null 2>&1; then
    launchctl bootout "$domain/$name"
fi
plutil -create xml1 "$agent"
plutil -insert Label -string "$name" "$agent"
plutil -insert ProgramArguments -array "$agent"
plutil -insert ProgramArguments.0 -string "$bin" "$agent"
plutil -insert ProgramArguments.1 -string "-daemon" "$agent"
plutil -insert KeepAlive -bool YES "$agent"
plutil -insert StandardOutPath -string "$log" "$agent"
plutil -insert StandardErrorPath -string "$log" "$agent"
launchctl bootstrap "$domain" "$agent"
