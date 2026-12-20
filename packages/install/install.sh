#!/bin/sh
# Установлення Svitlo OS. Додає один файл і одне посилання, нічого стандартного не змінює.

_FUNCTIONS=/etc/rc.d/functions
[ -f ${_FUNCTIONS} ] && . ${_FUNCTIONS}

[ -x /etc/init.d/framework ] || return 1

cp -f svitlo.init /etc/init.d/svitlo.new || return 1
if [ "$(md5sum < svitlo.init)" != "$(md5sum < /etc/init.d/svitlo.new)" ] ; then
	rm -f /etc/init.d/svitlo.new
	return 1
fi
chmod 755 /etc/init.d/svitlo.new || return 1
mv -f /etc/init.d/svitlo.new /etc/init.d/svitlo || return 1
ln -sf /etc/init.d/svitlo /etc/rc5.d/S96svitlo || return 1
rm -f svitlo.init

[ -d /mnt/us/svitlo ] && echo "1.1" > /mnt/us/svitlo/installed.txt
sync

return 0
