package executordeploy

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const WebSocketDir = "/var/lib/hephaestus/executor-ipc"
const WebDataDir = "/var/lib/hephaestus/data"
const UpdaterDir = "/run/hephaestus-executor-update"
const WebUpdaterDir = "/var/lib/hephaestus/executor-update"

var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// Bootstrap is fetched once from a loopback-only, expiring listener. The
// operator's command verifies the exact script before invoking bash.
func Bootstrap(h Host, container, nonce string, port int) (string, error) {
	if port < 1 || port > 65535 || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(nonce) || !regexp.MustCompile(`^/[a-zA-Z0-9_./-]+$`).MatchString(h.DockerSocket) {
		return "", fmt.Errorf("invalid deployment id")
	}
	if h.WebContainer && (!containerName.MatchString(container) || h.SocketDir != WebSocketDir || h.DataDir != WebDataDir) {
		return "", fmt.Errorf("unsupported web layout")
	}
	plan, err := Build(h)
	if err != nil {
		return "", err
	}
	_, body, _ := strings.Cut(plan.Command, "\n")
	body = strings.TrimSuffix(body, deployDelimiter+"\n")
	report := "curl --noproxy '*' -fsS"
	if container != "" {
		report = "docker exec " + shellQuote(container) + " wget -Y off -qO-"
	}
	report += " http://127.0.0.1:" + strconv.Itoa(port) + "/" + nonce
	pre := `set -euo pipefail
report() { ` + report + `/"$1" >/dev/null; }
trap 'if [[ $? != 0 ]]; then report failed || true; fi' EXIT
umask 077
[[ $(uname -s) == Linux && $(id -u) == 0 ]]
command -v docker >/dev/null
docker compose version >/dev/null
command -v iptables >/dev/null
command -v ip >/dev/null
command -v flock >/dev/null
export DOCKER_HOST=` + shellQuote("unix://"+h.DockerSocket) + "\nunset DOCKER_CONTEXT\n"
	socketDir, updateDir := shellQuote(h.SocketDir), shellQuote(UpdaterDir)
	if h.WebContainer {
		pre += `export HEPH_WEB_ROOT
HEPH_WEB_ROOT=$(docker inspect --type container --format '{{range .Mounts}}{{if eq .Destination "/var/lib/hephaestus"}}{{.Source}}{{end}}{{end}}' ` + shellQuote(container) + `)
[[ "$HEPH_WEB_ROOT" =~ ^/[a-zA-Z0-9_./-]+$ && "$HEPH_WEB_ROOT" != / && -d "$HEPH_WEB_ROOT/data" ]]
[[ $(realpath "$HEPH_WEB_ROOT/data") == "$HEPH_WEB_ROOT/data" ]]
[[ ! -L "$HEPH_WEB_ROOT/executor-ipc" && ! -L "$HEPH_WEB_ROOT/executor-update" ]]
`
		socketDir = `"$HEPH_WEB_ROOT/executor-ipc"`
		updateDir = `"$HEPH_WEB_ROOT/executor-update"`
	}
	pre += "image=" + shellQuote(h.Image) + "\n" + `docker pull "$image"
image_id=$(docker image inspect --format '{{.Id}}' "$image")
official=false
if [[ "$image" == ghcr.io/qiwentaidi/hephaestus-executor:* || "$image" == ghcr.io/qiwentaidi/hephaestus-executor@sha256:* ]]; then
  official=true
  if ! docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges --entrypoint /bin/sh "$image_id" -c 'test -x /usr/local/bin/docker-updater'; then
    echo 'This executor image predates automatic pairing. Retry when the new image is published.' >&2
    exit 1
  fi
fi
install -d -m 0755 /etc/hephaestus-executor
cd /etc/hephaestus-executor
exec 9>/etc/hephaestus-executor/install.lock
flock -n 9
`
	if h.WebContainer {
		pre += `printf 'HEPH_WEB_ROOT=%s\n' "$HEPH_WEB_ROOT" >/etc/hephaestus-executor/.env
`
	}
	// The update socket is deliberately separate from the manager mount.
	tail := "\nipc=" + socketDir + "\nupdate=" + updateDir + "\nuid=" + strconv.Itoa(h.UID) + "\ngid=" + strconv.Itoa(h.GID) + "\n" + `test -S "$ipc/executor.sock"
test -s "$ipc/executor.sock.session"
if [[ "$official" == true ]] && command -v systemctl >/dev/null && test -d /run/systemd/system; then
  helper=/etc/hephaestus-executor/docker-updater
  if docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges --entrypoint /bin/cat "$image_id" /usr/local/bin/docker-updater >"$helper.new" && test -s "$helper.new"; then
    chmod 0700 "$helper.new"
    mv "$helper.new" "$helper"
    install -d -m 0700 -o "$uid" -g "$gid" "$update"
    cat >/etc/systemd/system/hephaestus-executor-update.service <<UNIT
[Unit]
Description=Hephaestus executor updates
After=docker.service
Requires=docker.service
[Service]
Type=simple
Environment=DOCKER_HOST=$DOCKER_HOST
ExecStartPre=/usr/bin/install -d -m 0700 -o $uid -g $gid $ipc $update
ExecStartPre=/bin/bash /etc/hephaestus-executor/apply-network.sh
ExecStart=$helper -executor-socket $update/control.sock -executor-uid $uid -executor-gid $gid
Restart=on-failure
RestartSec=10
[Install]
WantedBy=multi-user.target
UNIT
    systemctl daemon-reload
    systemctl enable hephaestus-executor-update.service
    systemctl restart hephaestus-executor-update.service
  else
    echo 'Failed to extract the host updater.' >&2
    exit 1
  fi
fi
report verifying
trap - EXIT
echo 'Hephaestus executor installed.'
`
	return pre + body + tail, nil
}

func InstallCommand(script, container string, port int, ticket string) string {
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/" + ticket
	fetch := `curl --noproxy "*" -fsS "$1"`
	if container != "" {
		fetch = "docker exec " + container + ` wget -Y off -qO- "$1"`
	}
	verify := `f=$(mktemp); trap 'rm -f -- "$f"' EXIT; ` + fetch + ` >"$f"; echo "$2  $f" | sha256sum -c -; bash "$f"`
	return "sudo bash -ec " + shellQuote(verify) + " -- " + url + " " + fmt.Sprintf("%x", sha256.Sum256([]byte(script)))
}
