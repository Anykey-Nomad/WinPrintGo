# WinPrintGo

[English](#english) | [Русский](#русский)

---

## English

A standalone Windows GDI printing library for Go. Manages printer device contexts, sequential job processing, and NRGBA→BGR image conversion with SIMD acceleration.

### Features

- **Printer DC caching** — keeps the device context open between jobs to avoid CreateDC/DeleteDC overhead
- **Sequential print worker** — processes jobs one at a time with configurable timeout for hung GDI calls
- **SIMD NRGBA→BGR conversion** — AVX2-accelerated alpha premultiplication and channel reorder (8 pixels/pass)
- **Automatic printer detection** — caches the default printer and refreshes every 5 seconds
- **Zero application dependencies** — all configuration injected via callback interfaces

### Installation

```bash
go get github.com/Anykey-Nomad/WinPrintGo
```

### Usage

```go
package mainimport (
    "context"
    "log"
    "os"
    "os/signal"
    "time"

    winprint "github.com/Anykey-Nomad/WinPrintGo"
)

type myLogger struct{}
func (myLogger) Log(f string, a ...interface{})  { log.Printf(f, a...)
}
func (myLogger) Error(f string, a ...interface{}) { log.Printf("[ERROR] "+f, a...)
}

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
    defer stop()

    svc := winprint.New(
        winprint.WithLogger(myLogger{}),
        winprint.WithTelemetry(func(comp, status, detail, extra string) {
            log.Printf("[%s] %s: %s %s", comp, status, detail, extra)
        }),
        winprint.WithConfig(func() winprint.Config {
            return winprint.Config{CurrentPrinter: ""} // empty = system default
        }),
        winprint.WithTimeout(30 * time.Second),
        winprint.WithQueueSize(10),
    )

    // Start blocks until ctx is cancelled — must be launched in a goroutine.
    go svc.Start(ctx)

    // Queue a print job.
    ch := svc.QueuePrint("task_001")
    if ch != nil {
        img, _ := imaging.Open("photo.png") // or any image.Image
        ch <- img
    }

    // List printers.
    printers, _ := svc.ListPrinters()
    log.Printf("Available printers: %v", printers)

    <-ctx.Done()
}
```

### API

#### Types

| Type | Description |
|---|---|
| `PrinterService` | Main service struct managing printing |
| `Logger` | Interface: `Log(format, args...)` and `Error(format, args...)` |
| `TelemetryFunc` | Callback: `func(component, status, detail, extra string)` |
| `ConfigFunc` | Callback: `func() Config` |
| `Config` | Struct with `CurrentPrinter string` |

#### Functions

| Function | Description |
|---|---|
| `New(opts ...Option) *PrinterService` | Create a new service |
| `(*PrinterService).Start(ctx)` | Launch worker (blocks until ctx done) |
| `(*PrinterService).QueuePrint(taskID) chan<- image.Image` | Queue a print job (returns image channel) |
| `(*PrinterService).ListPrinters() ([]string, error)` | List installed printers |
| `(*PrinterService).RefreshCache()` | Force-refresh printer cache |

#### Options

| Option | Description |
|---|---|
| `WithLogger(Logger)` | Set the logger |
| `WithTelemetry(TelemetryFunc)` | Set the telemetry callback |
| `WithConfig(ConfigFunc)` | Set the config provider |
| `WithTimeout(time.Duration)` | GDI call timeout (default: 30s) |
| `WithQueueSize(int)` | Print queue capacity (default: 10) |

### Non-Windows

On non-Windows platforms, all methods are no-ops. `QueuePrint` returns `nil`, `ListPrinters` returns `nil, nil`.

### SIMD acceleration

Built with `GOEXPERIMENT=simd` on `amd64`, the NRGBA→BGR conversion uses AVX2 vectors to process 8 pixels per pass. Without SIMD, a scalar fallback is used.

```bash
GOEXPERIMENT=simd go build
```

### Architecture

```
WinPrintGo/
  winprint.go                — PrinterService, worker, GDI calls, BGR pool
  types_windows.go           — WinAPI types and DLL proc variables
  nrgba_bgr_simd.go          — SIMD NRGBA→BGR (AVX2, 8 px/pass)
  nrgba_bgr_scalar.go        — Scalar fallback NRGBA→BGR
  stub.go                    — Non-Windows no-op implementation
```

### License

MIT License.

---

## Русский

Автономная библиотека печати Windows GDI для Go. Управляет контекстами устройств принтеров, последовательной обработкой заданий и конвертацией NRGBA→BGR с SIMD-ускорением.

### Возможности

- **Кэширование DC принтера** — держит контекст устройства открытым между заданиями для снижения накладных расходов CreateDC/DeleteDC
- **Последовательный воркер печати** — обрабатывает задания по одному с настраиваемым таймаутом для зависших GDI-вызовов
- **SIMD-конвертация NRGBA→BGR** — AVX2-ускоренная премультипликация альфы и reorder каналов (8 пикселей/проход)
- **Автоматическое определение принтера** — кэширует принтер по умолчанию и обновляет каждые 5 секунд
- **Нулевые зависимости от приложения** — вся конфигурация инжектируется через callback-интерфейсы

### Установка

```bash
go get github.com/Anykey-Nomad/WinPrintGo
```

### Использование

```go
package mainimport (
    "context"
    "log"
    "os"
    "os/signal"
    "time"

    winprint "github.com/Anykey-Nomad/WinPrintGo"
)

type myLogger struct{}
func (myLogger) Log(f string, a ...interface{})  { log.Printf(f, a...)
}
func (myLogger) Error(f string, a ...interface{}) { log.Printf("[ERROR] "+f, a...)
}

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
    defer stop()

    svc := winprint.New(
        winprint.WithLogger(myLogger{}),
        winprint.WithTelemetry(func(comp, status, detail, extra string) {
            log.Printf("[%s] %s: %s %s", comp, status, detail, extra)
        }),
        winprint.WithConfig(func() winprint.Config {
            return winprint.Config{CurrentPrinter: ""} // пусто = системный по умолчанию
        }),
        winprint.WithTimeout(30 * time.Second),
        winprint.WithQueueSize(10),
    )

    // Start блокируется до завершения ctx — обязательно запускать в горутине.
    go svc.Start(ctx)

    // Поставить задание на печать.
    ch := svc.QueuePrint("task_001")
    if ch != nil {
        img, _ := imaging.Open("photo.png") // или любой image.Image
        ch <- img
    }

    // Список принтеров.
    printers, _ := svc.ListPrinters()
    log.Printf("Доступные принтеры: %v", printers)

    <-ctx.Done()
}
```

### API

#### Типы

| Тип | Описание |
|---|---|
| `PrinterService` | Основная структура управления печатью |
| `Logger` | Интерфейс: `Log(format, args...)` и `Error(format, args...)` |
| `TelemetryFunc` | Callback: `func(component, status, detail, extra string)` |
| `ConfigFunc` | Callback: `func() Config` |
| `Config` | Структура с `CurrentPrinter string` |

#### Функции

| Функция | Описание |
|---|---|
| `New(opts ...Option) *PrinterService` | Создать новый сервис |
| `(*PrinterService).Start(ctx)` | Запустить воркер (блокируется до ctx done) |
| `(*PrinterService).QueuePrint(taskID) chan<- image.Image` | Поставить задание на печать (возвращает канал изображений) |
| `(*PrinterService).ListPrinters() ([]string, error)` | Список установленных принтеров |
| `(*PrinterService).RefreshCache()` | Принудительное обновление кэша принтеров |

#### Опции

| Опция | Описание |
|---|---|
| `WithLogger(Logger)` | Установить логгер |
| `WithTelemetry(TelemetryFunc)` | Установить callback телеметрии |
| `WithConfig(ConfigFunc)` | Установить провайдер конфигурации |
| `WithTimeout(time.Duration)` | Таймаут GDI-вызова (по умолчанию: 30с) |
| `WithQueueSize(int)` | Ёмкость очереди печати (по умолчанию: 10) |

### Не-Windows

На не-Windows платформах все методы — no-op. `QueuePrint` возвращает `nil`, `ListPrinters` возвращает `nil, nil`.

### SIMD-ускорение

При сборке с `GOEXPERIMENT=simd` на `amd64` конвертация NRGBA→BGR использует векторы AVX2 для обработки 8 пикселей за проход. Без SIMD используется scalar-фолбэк.

```bash
GOEXPERIMENT=simd go build
```

### Архитектура

```
WinPrintGo/
  winprint.go                — PrinterService, воркер, GDI-вызовы, BGR-пул
  types_windows.go           — WinAPI-типы и переменные DLL-процов
  nrgba_bgr_simd.go          — SIMD NRGBA→BGR (AVX2, 8 пикс/проход)
  nrgba_bgr_scalar.go        — Scalar-фолбэк NRGBA→BGR
  stub.go                    — Не-Windows no-op реализация
```

### Лицензия

MIT License.
