# Файлы YaGo для скачивания

Все платформы используют [одну страницу загрузок](https://github.com/OLDest/yago-releases/releases/latest). Для установки выберите файл своей системы.

| Файл | Назначение |
| --- | --- |
| `YaGo.exe` | Windows x64 |
| `YaGo-android.apk` | Универсальная сборка Android для ARM64 и ARMv7 |
| `YaGo-linux-amd64.tar.gz` | Linux x86_64 |
| `voice-ru.zip` | Дополнительная русская модель и библиотеки для голосового поиска в Windows |
| `YaGo-<версия>-source.zip` | Исходники, документация и скрипты сборки |
| `SHA256SUMS.txt` | Контрольные суммы трёх сборок и пакета голосового поиска |
| `YaGo-android.apk.sha256` | Отдельная контрольная сумма APK |
| `updates.json` | Подписанный манифест для встроенного обновления Windows и Android |
| `LICENSE` и `THIRD_PARTY_NOTICES.txt` | Лицензия и уведомления о зависимостях |

## Как сверить файл

Скачайте `SHA256SUMS.txt` из той же версии, что и приложение. Сравните значение для вашего файла с результатом команды в папке загрузок.

**Windows, PowerShell**

```powershell
Get-FileHash -Algorithm SHA256 -LiteralPath .\YaGo.exe
```

**Linux**

```sh
sha256sum YaGo-linux-amd64.tar.gz
```

При несовпадении контрольных сумм не запускайте файл. Проверьте версию и загрузите файл заново.

[Установка и вход](../README.md) · [Обновление](../docs/HELP.md) · [Сборка из исходников](../docs/BUILD.md)
