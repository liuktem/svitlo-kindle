#!/bin/sh
# Видалення Svitlo OS

rm -f /etc/rc5.d/S96svitlo /etc/init.d/svitlo
rm -rf /var/local/svitlo
rm -f /mnt/us/svitlo/installed.txt
sync

return 0
