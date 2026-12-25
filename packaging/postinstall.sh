#!/bin/sh
set -e

if [ "$1" = configure ] || [ "$1" = abort-upgrade ] || [ "$1" = abort-deconfigure ] || [ "$1" = abort-remove ]; then
	# undoes the mask left by a remove, so a reinstall can start again.
	deb-systemd-helper unmask litolchess-server.service >/dev/null || true

	# enabled on a fresh install, and left as the admin set it on an upgrade.
	if deb-systemd-helper --quiet was-enabled litolchess-server.service; then
		deb-systemd-helper enable litolchess-server.service >/dev/null || true
	else
		deb-systemd-helper update-state litolchess-server.service >/dev/null || true
	fi

	if [ -d /run/systemd/system ]; then
		systemctl --system daemon-reload >/dev/null || true
		if [ -n "$2" ]; then
			action=restart
		else
			action=start
		fi
		deb-systemd-invoke "$action" litolchess-server.service >/dev/null || true
	fi
fi
