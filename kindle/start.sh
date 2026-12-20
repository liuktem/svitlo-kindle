#!/bin/sh
# Запускає Svitlo замість стандартного інтерфейсу. Працює з копії у /var/tmp,
# щоб не заважати підключенню Kindle до комп'ютера.

DIR=/mnt/us/svitlo
STATE=/var/local/svitlo
LOG=/var/tmp/svitlo.log
FRAMEWORK=/etc/init.d/framework

cd /
exec >>${LOG} 2>&1
save_log() { [ -d ${DIR} ] && tail -n 200 ${LOG} > ${DIR}/log.txt ; }
say() { echo "start: $*" ; }

mkdir -p ${STATE}
if [ -f ${DIR}/reset.txt ] ; then
	rm -f ${DIR}/reset.txt
	echo 0 > ${STATE}/fails
fi

# Три невдалі запуски поспіль - лишаємо звичайну систему
fails=$(cat ${STATE}/fails 2>/dev/null)
case "${fails}" in ''|*[!0-9]*) fails=0 ;; esac
if [ ${fails} -ge 3 ] ; then
	say "вимкнено після ${fails} невдалих запусків"
	save_log
	exit 0
fi
echo $((fails + 1)) > ${STATE}/fails
sync

# Перевіряємо програму ДО зупинки стандартного інтерфейсу
APP=
for t in /var/tmp /dev/shm /tmp ; do
	rm -f ${t}/svitlo
	if cp -f ${DIR}/svitlo ${t}/svitlo && [ "$(md5sum < ${DIR}/svitlo)" = "$(md5sum < ${t}/svitlo)" ] && chmod 755 ${t}/svitlo && ${t}/svitlo --check ; then
		APP=${t}/svitlo
		break
	fi
	rm -f ${t}/svitlo
done
if [ -z "${APP}" ] ; then
	say "програма не пройшла перевірку, лишаю звичайну систему"
	df
	save_log
	exit 0
fi
say "запуск ${APP}, ядро $(uname -r)"
save_log

${FRAMEWORK} stop
sleep 3
lipc-set-prop com.lab126.powerd preventScreenSaver 1
[ -e /proc/keypad ] && echo unlock > /proc/keypad
[ -e /proc/fiveway ] && echo unlock > /proc/fiveway
( for s in 30 90 480 ; do sleep ${s} ; save_log ; done ) &
LOGGER=$!

try=1
while : ; do
	${APP}
	rc=$?
	say "програма завершилася, код ${rc}"
	[ ${rc} -eq 0 ] && break
	[ ${try} -ge 3 ] && break
	try=$((try + 1))
	sleep 5
done

kill ${LOGGER} 2>/dev/null
[ ${rc} -eq 0 ] && echo 0 > ${STATE}/fails
save_log
rm -f ${APP}
lipc-set-prop com.lab126.powerd preventScreenSaver 0
${FRAMEWORK} start
