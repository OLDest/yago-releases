# YaGo

YaGo распространяется под **GPL-3.0-only**. Это независимый неофициальный плеер. Проект не связан с Яндексом, МТС, сервисом «Звук» и другими правообладателями.

<img src="assets/icon.png" width="72" alt="Значок YaGo">

Слушайте МТС Музыку, Яндекс Музыку, Звук, Musify и свою музыку в одном плеере на Windows, Android и Linux. Можно выбрать один источник или объединить поиск, избранное, плейлисты и волну.

## Скачать YaGo {{VERSION}}

**Скачиваний за всё время — около {{DOWNLOADS}}**

| Система | Файл | Требования |
| --- | --- | --- |
| Windows | [YaGo.exe](https://github.com/OLDest/yago-releases/releases/latest/download/YaGo.exe) | x64 |
| Android | [YaGo-android.apk](https://github.com/OLDest/yago-releases/releases/latest/download/YaGo-android.apk) | Android 8.0+, ARM64 или ARMv7, OpenGL ES 3.0 |
| Linux | [YaGo-linux-amd64.tar.gz](https://github.com/OLDest/yago-releases/releases/latest/download/YaGo-linux-amd64.tar.gz) | x86_64, glibc 2.34+, Wayland или X11 |

[Все файлы релиза](https://github.com/OLDest/yago-releases/releases/latest) · [Что изменилось](source/RELEASE_NOTES.md) · [Проверка файлов](source/distribution/README.md)

**Windows.** Сохраните EXE в отдельной папке и запустите. Для голосового поиска распакуйте папку `voice-ru` из [voice-ru.zip](https://github.com/OLDest/yago-releases/releases/latest/download/voice-ru.zip) рядом с EXE.

**Android.** Установите APK и разрешите уведомления для управления музыкой из шторки. Для голосового поиска используется системное распознавание речи.

**Linux.** Распакуйте архив и запустите `./YaGo` из папки приложения. Нужны EGL/OpenGL ES, XKB и ALSA. В Windows и Linux сохраняйте папку `state` при обновлении.

## Подключить музыку

| Источник | Windows | Android | Linux |
| --- | :---: | :---: | :---: |
| [Яндекс Музыка](#яндекс-музыка) | Да | Да | Да |
| [МТС Музыка](#мтс-музыка) | Да | Да | Да |
| [Звук](#звук) | Да | Да | Да |
| [Musify](#musify) | Да | Да | Да |
| [Navidrome и OpenSubsonic](source/README.md#navidrome-и-opensubsonic) | Да | Да | Да |
| [Папка с музыкой на устройстве](source/docs/PLAYER.md#своя-папка-с-музыкой) | Да | Да | Да |

Нажмите название источника в таблице, чтобы открыть инструкцию. Для входа в сервис откройте **«Профиль → Аккаунты»**. В разделе **«Профиль → Источники музыки»** выберите один сервис или «Все источники».

### Яндекс Музыка

Выберите «Подключить Яндекс». Откройте [ya.ru/device](https://ya.ru/device), введите код из YaGo и подтвердите вход.

### МТС Музыка

Выберите «Подключить МТС Музыку» и нажмите «Войти через МТС ID». После входа вернитесь в YaGo и нажмите «Применить». В Linux для входа нужен Chrome, Chromium или Microsoft Edge.

### Звук

Выберите «Подключить Звук» и войдите в открывшемся окне. В Linux для входа нужен Chrome, Chromium или Microsoft Edge.

### Musify

Поиск и чарты доступны без входа. Для доступа к своему профилю выберите «Подключить Musify» и войдите в аккаунт.

## Что умеет плеер

- [Волна](source/docs/PLAYER.md#волна) с выбором жанров, настроения и языка. Для серверной библиотеки доступны жанры и десятилетия.
- [Плейлисты и загрузки](source/docs/PLAYER.md#плейлисты-и-загрузки) с автоскачиванием и лимитом памяти. На Android плеер может переключаться между онлайн-очередью и скачанными треками.
- [Воспроизведение](source/docs/PLAYER.md#воспроизведение) с перемоткой, шафлом, плавными переходами и восстановлением позиции после перезапуска.
- [Горячие клавиши Windows и голосовые команды](source/docs/PLAYER.md#клавиши-windows-и-голос), [Android Auto и кнопки на руле](source/docs/PLAYER.md#android-и-android-auto).

## Помощь и исходники

[Установка и вход](source/README.md) · [Руководство по плееру](source/docs/PLAYER.md) · [Обновление и решение проблем](source/docs/HELP.md) · [Сообщить об ошибке](https://github.com/OLDest/yago-releases/issues)

Публичный репозиторий хранит один актуальный релиз и [снимок исходников](source/) без истории разработки. Файлов в снимке — {{SOURCE_COUNT}}. Скачайте [YaGo-{{VERSION}}-source.zip](https://github.com/OLDest/yago-releases/releases/download/v{{VERSION}}/YaGo-{{VERSION}}-source.zip) и откройте [инструкцию по сборке](source/docs/BUILD.md).

[Лицензия](LICENSE) · [Уведомления о зависимостях](source/THIRD_PARTY_NOTICES.txt)
