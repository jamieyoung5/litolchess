#!/bin/sh
set -e

if [ "$1" = remove ] && [ -d /run/systemd/system ]; then
	systemctl --system daemon-reload >/dev/null || true
fi

if [ -x /usr/bin/deb-systemd-helper ]; then
	if [ "$1" = remove ]; then
		deb-systemd-helper mask litolchess-server.service >/dev/null || true
	fi
	if [ "$1" = purge ]; then
		deb-systemd-helper purge litolchess-server.service >/dev/null || true
		deb-systemd-helper unmask litolchess-server.service >/dev/null || true
	fi
fi

# saved games and the server's identity are removed only on a purge.
if [ "$1" = purge ]; then
	rm -rf /var/lib/litolchess-server /var/lib/private/litolchess-server
fi
