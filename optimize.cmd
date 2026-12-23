@echo off
"%~dp0clash-route.exe" --service github --service google --service google-all --service cloudflare --service x --service meta --service dxstudio --service fal %*
