# fiber-client-pool

HTTP-клиентский пул на базе **Fiber Client** с интерфейсом в стиле **Resty**.  
Проект демонстрирует реализацию производительного и безопасного HTTP-клиента, а также пул соединений с round-robin распределением.

---

## Установка

```bash
go get github.com/d1mk9/fiber-client-pool
```

---

## Быстрый старт

### Использование одиночного клиента

```go
package main

import (
    "fmt"
    "log"

    "fiberclientpool/pkg/config"
    "fiberclientpool/pkg/client"
)

func main() {
    cfg := config.DefaultConfig()
    c := client.New(cfg)
    defer c.Close()

    res, err := c.R().
        EnableTrace().
        Get("https://httpbin.org/get")
    if err != nil {
        log.Fatal(err)
    }

    fmt.Println("Status:", res.StatusCode)
    fmt.Println("Body:", res.String())
    fmt.Println("Content-Type:", res.Header("Content-Type"))
    fmt.Printf("Trace: %+v\n", res.Request.TraceInfo())
}
```

---

### Использование пула клиентов

```go
package main

import (
    "fmt"
    "log"

    "fiberclientpool/pkg/config"
    "fiberclientpool/pkg/pool"
)

func main() {
    cfg := config.DefaultConfig()
    p := pool.New(cfg)
    defer p.Close()

    res, err := p.R().Get("https://httpbin.org/get")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("Status:", res.StatusCode)
    fmt.Println("Body:", res.String())
    fmt.Println("Content-Type:", res.Header("Content-Type"))

    res, err = p.R().
        SetHeader("Authorization", "Bearer mytoken").
        SetJSON(map[string]string{"hello": "world"}).
        Post("https://httpbin.org/post")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("Status:", res.StatusCode)
    fmt.Println("Body:", res.String())

    res, _ = p.R().
        EnableTrace().
        Get("https://httpbin.org/get")
    fmt.Printf("Trace: %+v\n", res.Request.TraceInfo())
}
```

---

## Основные возможности

✅ Поддержка всех HTTP-методов  
✅ Контекст и отмена (`WithContext`)  
✅ Повтор запросов с backoff  
✅ Трассировка (`Start`, `FirstByte`, `End`, `Err`)  
✅ Ограничение размера ответа  
✅ Потоковая запись (`SetOutput`)  
✅ Пул клиентов  
✅ Тесты и бенчмарки

---

## Что было доработано и почему

| Направление | Изменение | Причина |
|--------------|------------|----------|
| **Транспорт** | Добавлен `fiberBufferOnce` и `doHTTP` (fallback) | Повышена производительность на типовых запросах и сохранена совместимость с нестандартными телами (например, io.Reader) |
| **Создание вызова** | Новый `newHTTPCall()` с контекстом и лимитами | Обеспечивает единый путь конфигурации запроса и корректную обработку отмены и ограничений |
| **Ошибки** | Вынесены `ErrResponseTooLarge`, `ErrRetryableStatus` | Для обработки retry и лимитов |
| **Пул** | Реализован `ClientPool` с RR | Повышает пропускную способность при высокой параллельности без синхронизационных блокировок |
| **Бенчмарки** | Добавлены все сценарии | Даёт измеримую метрику эффективности по сравнению с Resty |
| **Тесты** | Покрытие всех сценариев + race | Для надёжности |

---

## Бенчмарки

```bash
go test -benchmem -bench . ./pkg -v -count=1
```

| Benchmark | Resty | Fiber Client | Прирост |
|------------|--------|---------------|----------|
| Small JSON | 32 µs / 9.3 KB | **29 µs / 7.1 KB** | +10% |
| Large 2 MiB | 1.07 ms / 12.7 MB | **0.37 ms / 8.4 MB** | 3× быстрее |
| Stream 8 MiB | 0.80 ms | **0.79 ms** | паритет |
| Retry 5xx→200 | 33 µs | **29 µs** | +15% |
| Parallel small | 11 µs / 8.8 KB | **10 µs / 6.4 KB** | +12% |
| Pool (8 клиентов) | — | **-15% latency** | RR |

---

## Обоснование потокобезопасности

Request специально не потокобезопасен — как и в Resty или http.Request.
Каждый вызов client.R() или pool.R() возвращает новый экземпляр, который живёт в одной горутине и используется для одного HTTP-вызова.

Потокобезопасность обеспечена на уровне клиента и пула — они создают и раздают независимые Request.
Поэтому разделять один Request между потоками просто не нужно и не имеет смысла.

Мьютексы внутри Request оставлены только для двух вещей:
    1.    Защита traceInfo во время параллельных чтений/записей (трассировка запроса).
    2.    Изоляция от случайных гонок при одновременном вызове сеттеров и execute() (тестовое покрытие под -race).


Итого: Request — изолированный объект “на один вызов”.
Потокобезопасность достигается архитектурно, а не синхронизацией всего подряд.
Локи внутри — страховка и защита трассировки.

---

## Итог

Проект демонстрирует:
    •    работу с HTTP, context, io и конкурентными примитивами Go;
    •    продуманное проектирование API и разделение пакетов;
    •    внимание к производительности и измерениям (bench, allocs, SetBytes);
    •    системный подход к тестированию и отладке (httptest, -race, trace).

В итоге получился лёгкий и расширяемый клиент, близкий по удобству к Resty,
но более быстрый и оптимизированный под реальные нагрузки.

