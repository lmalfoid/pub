#!/bin/sh
# Runs on go-via-web from the unpacked bundle dir: installs or upgrades the
# lmalfoid service. Caddy (binary, block) is touched only when the bundle
# carries `caddy` or `Caddyfile`: a chapter deploy leaves the shared Caddy alone.
# Idempotent.
set -eu
D=doas
$D -n true
sha256sum -c SHA256SUMS

if ! id lmalfoid >/dev/null 2>&1; then
	$D -n addgroup -S lmalfoid
	$D -n adduser -S -D -H -h /var/lib/lmalfoid -s /sbin/nologin -G lmalfoid lmalfoid
fi
$D -n install -d -o lmalfoid -g lmalfoid -m 750 /var/lib/lmalfoid

# Session key: made here, never printed or copied off the host.
if ! $D -n test -f /etc/lmalfoid.env; then
	key=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
	printf 'VIA_SESSION_KEY=%s\n' "$key" | $D -n tee /etc/lmalfoid.env >/dev/null
	unset key
	$D -n chown root:root /etc/lmalfoid.env
	$D -n chmod 600 /etc/lmalfoid.env
fi
# Author code (notes moderation, redeemed on /me): made once here, never
# printed; read it with `doas grep AUTHOR_CODE /etc/lmalfoid.env`.
if ! $D -n grep -q '^AUTHOR_CODE=' /etc/lmalfoid.env; then
	code=$(tr -dc 'A-HJ-NP-Z2-9' </dev/urandom | head -c 32)
	printf 'AUTHOR_CODE=%s\n' "$code" | $D -n tee -a /etc/lmalfoid.env >/dev/null
	unset code
fi
# Push alerts key (VAPID, push.go): made once by the binary, never printed.
if ! $D -n grep -q '^VAPID_KEY=' /etc/lmalfoid.env; then
	vk=$(./lmalfoid-pub vapid-key)
	printf 'VAPID_KEY=%s\n' "$vk" | $D -n tee -a /etc/lmalfoid.env >/dev/null
	unset vk
fi

if [ -f /usr/local/bin/lmalfoid-pub ]; then
	$D -n cp -p /usr/local/bin/lmalfoid-pub /usr/local/bin/lmalfoid-pub.prev
fi
$D -n install -m 755 lmalfoid-pub /usr/local/bin/lmalfoid-pub
$D -n install -m 755 lmalfoid.initd /etc/init.d/lmalfoid
$D -n rc-update add lmalfoid default >/dev/null 2>&1 || true
$D -n rc-service lmalfoid restart
sleep 2
up=$(wget -qO- http://127.0.0.1:8083/healthz) || { echo "upstream down; /usr/local/bin/lmalfoid-pub.prev is kept" >&2; exit 1; }
echo "upstream: $up"

# Caddy, only when the bundle carries it. `caddy` (custom build: brotli +
# ratelimit) is installed when it differs. The lmalfoid block runs from its
# first comment line to "# end lmalfoid" and is replaced whole.
if [ ! -f caddy ] && [ ! -f Caddyfile ]; then
	echo "caddy: not in bundle, left alone"
	exit 0
fi
C=/etc/caddy/Caddyfile
MARK='# Appended to /etc/caddy/Caddyfile on go-via-web'
new_bin=0
if [ -f caddy ] && ! cmp -s caddy /usr/local/bin/caddy; then
	$D -n cp -p /usr/local/bin/caddy /usr/local/bin/caddy.prev
	$D -n install -m 755 caddy /usr/local/bin/caddy
	new_bin=1
fi
undo_bin() { [ $new_bin = 0 ] || $D -n cp -p /usr/local/bin/caddy.prev /usr/local/bin/caddy; }
if [ ! -f Caddyfile ]; then cp $C Caddyfile.new; else
start=$(grep -n "^$MARK" $C | head -1 | cut -d: -f1 || true)
if [ -z "$start" ]; then
	{ cat $C; echo; cat Caddyfile; } >Caddyfile.new
elif grep -q '^# end lmalfoid$' $C; then
	awk -v m="$MARK" 'index($0, m) == 1 { skip = 1 } !skip { print } /^# end lmalfoid$/ { skip = 0 }' $C >Caddyfile.new
	cat Caddyfile >>Caddyfile.new
else
	echo "lmalfoid block in $C is not the one deployed; left alone" >&2
	undo_bin
	exit 1
fi
fi
if [ $new_bin = 1 ] || ! cmp -s Caddyfile.new $C; then
	$D -n cp -p $C $C.pre-lmalfoid
	$D -n install -m 644 Caddyfile.new $C
	if ! $D -n rc-service caddy checkconfig; then
		$D -n cp -p $C.pre-lmalfoid $C
		undo_bin
		echo "caddy config invalid; restored" >&2
		exit 1
	fi
	if [ $new_bin = 1 ]; then
		$D -n rc-service caddy restart # a new binary needs a restart, not a reload
		sleep 3
	else
		$D -n rc-service caddy reload
	fi
fi
echo "caddy modules: $(/usr/local/bin/caddy list-modules 2>/dev/null | grep -c -E 'rate_limit|encoders.br')"
echo "go-via.dev: $(wget -qO- https://go-via.dev/healthz)"
