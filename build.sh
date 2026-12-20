#!/bin/sh
# Збирає інсталятор: dist/SvitloInstaller.exe
#
# Потрібні два компілятори Go: 1.17 для Kindle (новіші не підтримують ядро 2.6.26)
# і 1.24+ для Windows. Шляхи можна задати змінними GO117 і GO.
#
# Пакети оновлень packages/*.bin вже зібрані. Щоб зібрати їх заново після зміни
# скриптів, вкажіть шлях до KindleTool: KINDLETOOL=/path/kindletool ./build.sh
set -e
cd "$(dirname "$0")"
GO117=${GO117:-go1.17.13}
GO=${GO:-go}

if [ -n "$KINDLETOOL" ]; then
	for m in k3g k3w k3gb; do
		(cd packages/install && "$KINDLETOOL" create ota -d $m install.sh svitlo.init ../update_install_$m.bin)
		(cd packages/uninstall && "$KINDLETOOL" create ota -d $m uninstall.sh ../update_uninstall_$m.bin)
	done
fi

rm -rf installer/files
mkdir -p installer/files dist
(cd kindle/app && CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=5 "$GO117" build -trimpath \
	-ldflags "-s -w -X main.buildTime=$(date +%s)" -o ../../installer/files/svitlo .)
cp kindle/start.sh packages/*.bin third_party/jailbreak/*_install.bin installer/files/
(cd installer && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 "$GO" build -trimpath \
	-ldflags "-s -w -H windowsgui" -o ../dist/SvitloInstaller.exe .)
ls -l dist
