#!/usr/bin/env bash
#
# Checks that the systemd service in deploy/lxc lets the agent do its job. A
# stand-in for the agent does what a run needs: read root's known_hosts, create
# a cgroup like pct does, change a sysctl and install setuid programs.
#
# It replaces /usr/local/bin/lighthouse and reinstalls packages, so run it on a
# throwaway machine:   sudo CI=true scripts/integration/agent-service.sh
set -euo pipefail
cd "$(dirname "$0")/../.."

[ "${GITHUB_ACTIONS:-}" = true ] || [ "${CI:-}" = true ] || { echo "only for throwaway machines, see the comment in $0" >&2; exit 1; }

RESULT=/run/lighthouse-agent-test
UNIT=/etc/systemd/system/lighthouse-agent.service

apt-get update -qq
install -d -m 0700 /root/.ssh /etc/lighthouse
echo test >>/root/.ssh/known_hosts
cp deploy/lxc/agent.env.example /etc/lighthouse/agent.env

cat >/usr/local/bin/lighthouse <<'AGENT'
#!/usr/bin/env bash
set -eux
[ "$#" -eq 3 ]
[ "$2" = "--schedule=0 0 4 * * *" ]
cat /root/.ssh/known_hosts
mkdir /sys/fs/cgroup/lighthouse-test
rmdir /sys/fs/cgroup/lighthouse-test
sysctl -w vm.overcommit_memory="$(sysctl -n vm.overcommit_memory)"
apt-get install -y --reinstall sudo passwd
echo passed >/run/lighthouse-agent-test
AGENT
chmod +x /usr/local/bin/lighthouse

# Wait for the run to end, and don't start it again.
sed 's/^Type=.*/Type=oneshot/; s/^Restart=.*/Restart=no/' deploy/lxc/lighthouse-agent.service >"$UNIT"
rm -f "$RESULT"
systemctl daemon-reload
systemctl start lighthouse-agent || true
journalctl -u lighthouse-agent -o cat --no-pager | tail -n 60

[ "$(cat "$RESULT" 2>/dev/null)" = passed ] || { echo "FAIL: the service can't do what the agent needs" >&2; exit 1; }
echo "PASS: agent service"
