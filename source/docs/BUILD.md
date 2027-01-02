# Сборка YaGo из исходников

[Установка готовой версии](../README.md) · [Windows](#windows-x64) · [Linux](#linux-x86_64) · [Android](#android-на-windows-x64)

В [последнем релизе](https://github.com/OLDest/yago-releases/releases/latest) выберите `YaGo-<версия>-source.zip`. Распакуйте архив и перейдите в каталог с `go.mod`. В автоматическом архиве GitHub «Source code» тот же каталог находится внутри `source/`.

Для сборки версии 0.11.29 используйте отдельную, доступную для записи копию [Go 1.27.4](https://go.dev/dl/). Скрипт `prepare-toolchain.ps1` проверяет SHA-256 и меняет один файл стандартной библиотеки для [экономии памяти](../toolchain-patches/README.md). При первом запуске нужен интернет для загрузки зависимостей из `go.mod` и `go.sum`.

## Windows x64

Скрипты сборки EXE и APK рассчитаны на Windows x64 и PowerShell. Выберите короткий путь без пробелов, например `C:\YaGo`. Сохраните архив `go1.27.4.windows-amd64.zip` в корне проекта под именем `go-toolchain.zip`. Если у вас задан `GOBIN`, укажите в нём полный путь к `.tools\gopath\bin` проекта на время сборки.

```powershell
.\setup.ps1
.\go.ps1 vet ./...
.\go.ps1 test -count=1 ./...
.\build.ps1
```

`setup.ps1` проверяет и распаковывает архив в `.tools\go`. Скрипт `build.ps1` создаёт значки, устанавливает `rsrc` версии 0.10.2 и применяет исправление восстановления звука WASAPI к отдельной копии модуля Oto. Сборка идёт без CGO.

Результат — `YaGo.exe` в корне проекта. Для голосового поиска распакуйте `voice-ru.zip` из того же релиза рядом с EXE. Должны появиться `voice-ru\bin\libvosk.dll` и `voice-ru\model`.

## Linux x86_64

Релиз собран на Debian 13 и требует glibc 2.34 или новее. Для запуска нужны графическая сессия Wayland или X11, EGL/OpenGL ES, XKB и ALSA. На Windows и Linux плеер по умолчанию создаёт папку `state` рядом с исполняемым файлом. Выберите каталог с правом записи.

Для сборки по сценарию GitHub Actions установите PowerShell 7 (`pwsh`) и добавьте каталог `bin` отдельной копии Go 1.27.4 в начало `PATH`. В Debian установите зависимости из [конфигурации сборки](../.github/workflows/build.yml) вместе с компилятором C и `pkg-config`.

```bash
sudo apt-get update
sudo apt-get install build-essential pkg-config libwayland-dev libxkbcommon-x11-dev \
  libx11-xcb-dev libegl1-mesa-dev libgles2-mesa-dev libxcursor-dev \
  libxfixes-dev libasound2-dev libvulkan-dev
go version
go env GOROOT
```

Убедитесь, что `GOROOT` указывает на выделенную копию Go. Затем в том же терминале выполните сборку.

```bash
pwsh -NoProfile -File ./prepare-toolchain.ps1 -ToolchainRoot "$(go env GOROOT)"
export CGO_ENABLED=1
go vet ./...
go test -count=1 ./...
go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o YaGo .
./YaGo
```

Команда создаёт исполняемый файл `YaGo`. В релизе он упакован в `YaGo-linux-amd64.tar.gz`.

## Android на Windows x64

Выполните подготовку Go и тесты из раздела Windows. Сборку EXE можно пропустить. Установите JDK 17 x64 и компоненты Android SDK для Windows в каталог проекта. Пути заданы в `android-env.ps1`. В `.tools\jdk` должен быть ровно один подкаталог с JDK.

| Компонент | Путь относительно корня проекта |
| --- | --- |
| JDK 17 | `.tools\jdk\jdk-17\bin\javac.exe` |
| SDK Platform 35 | `.tools\android-sdk\platforms\android-35\android.jar` |
| SDK Build Tools 35.0.0 | `.tools\android-sdk\build-tools\35.0.0` |
| NDK r27c | `.tools\android-sdk\ndk\27.2.12479018` |

В SDK Manager выберите каталог `.tools\android-sdk` и установите перечисленные версии компонентов. Скрипт `setup-android.ps1` нужен только для распаковки заранее скачанных архивов.

```powershell
.\go.ps1 install gioui.org/cmd/gogio@v0.10.3
.\build-android-native.ps1
.\package-android.ps1
.\verify-android.ps1
```

Скрипт сборки ищет `gogio.exe` в `.tools\gopath\bin` и объединяет обе архитектуры в `.tools\android-build\YaGo.aar`. Упаковка создаёт `YaGo-android.apk`, проверяет подпись и выравнивание. Последний скрипт проверяет манифест и JNI для обеих архитектур и записывает `YaGo-android.apk.sha256`.

Один APK поддерживает ARM64 (`arm64-v8a`) и ARMv7 (`armeabi-v7a`). Нужны Android 8.0 или новее и OpenGL ES 3.0. Пакет — `com.yago.mobile`, целевой API — 35.

В версии 0.11.29 указан `versionCode=59`. Для следующих версий увеличивайте номер в манифесте, `build-android-native.ps1` и `android_auth_manifest_test.go`.

**Подпись APK.** Для обновления сохраните ключ предыдущей сборки и проверьте совпадение SHA-256 сертификатов обоих APK через `apksigner verify --print-certs`. Если файла `.tools\android-signing\yago-test.keystore` нет, `package-android.ps1` создаст новый ключ. У такого APK будет другой сертификат. Храните резервную копию ключа в защищённом месте вне репозитория.
