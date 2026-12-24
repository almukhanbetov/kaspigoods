#!/usr/bin/env bash
# Настройка SSH для deploy.yml из Secrets VPS_HOST, VPS_PORT, VPS_USER, VPS_SSH_KEY, VPS_KNOWN_HOSTS.
# Значения Secrets не выводятся. Подлинность сервера проверяется строго (StrictHostKeyChecking=yes).
set -euo pipefail

for v in VPS_HOST VPS_PORT VPS_USER VPS_SSH_KEY VPS_KNOWN_HOSTS; do
  if [ -z "${!v:-}" ]; then echo "::error::Secret $v is empty or missing"; exit 1; fi
done
case "$VPS_PORT" in *[!0-9]*) echo "::error::VPS_PORT must be a number"; exit 1;; esac

install -d -m 700 "$HOME/.ssh"
umask 077
printf '%s\n' "$VPS_SSH_KEY" | tr -d '\r' > "$HOME/.ssh/kg_deploy"
printf '%s\n' "$VPS_KNOWN_HOSTS" | tr -d '\r' > "$HOME/.ssh/kg_known_hosts"

if ! ssh-keygen -y -f "$HOME/.ssh/kg_deploy" > /dev/null 2>&1; then
  echo "::error::VPS_SSH_KEY is not a valid unencrypted private key"; exit 1
fi
if [ "$VPS_PORT" = "22" ]; then lookup="$VPS_HOST"; else lookup="[$VPS_HOST]:$VPS_PORT"; fi
if ! ssh-keygen -F "$lookup" -f "$HOME/.ssh/kg_known_hosts" > /dev/null; then
  echo "::error::VPS_KNOWN_HOSTS has no entry for this host and port. For a non-22 port it must use the [host]:port form (ssh-keyscan -p PORT HOST)."
  exit 1
fi

cat > "$HOME/.ssh/config" <<EOF
Host kg-vps
  HostName $VPS_HOST
  Port $VPS_PORT
  User $VPS_USER
  IdentityFile $HOME/.ssh/kg_deploy
  IdentitiesOnly yes
  UserKnownHostsFile $HOME/.ssh/kg_known_hosts
  StrictHostKeyChecking yes
  BatchMode yes
  ConnectTimeout 15
  ServerAliveInterval 15
EOF

echo "SSH configured: $(grep -cv '^#' "$HOME/.ssh/kg_known_hosts") host key entr(y/ies), strict host key checking on"
echo "Deploy key fingerprint: $(ssh-keygen -lf "$HOME/.ssh/kg_deploy" | awk '{print $2}')"
