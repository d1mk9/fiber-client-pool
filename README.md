# fiber-client-pool

HTTP‑клиентский пул на базе **Fiber Client** с интерфейсом в стиле **Resty**.  
Проект показывает компактную реализацию производительного HTTP‑клиента и пула с round‑robin распределением, стримингом ответов, ретраями и базовой трассировкой.

---

## Установка

```bash
go get github.com/d1mk9/fiber-client-pool
```

---

## Быстрый старт

### Одиночный клиент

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

### Пул клиентов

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

    // простой GET
    res, err := p.R().Get("https://httpbin.org/get")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("Status:", res.StatusCode)
    fmt.Println("Body:", res.String())
    fmt.Println("Content-Type:", res.Header("Content-Type"))

    // POST с JSON
    res, err = p.R().
        SetHeader("Authorization", "Bearer mytoken").
        SetJSON(map[string]string{"hello": "world"}).
        Post("https://httpbin.org/post")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("Status:", res.StatusCode)
    fmt.Println("Body:", res.String())

    // с трассировкой
    res, _ = p.R().
        EnableTrace().
        Get("https://httpbin.org/get")
    fmt.Printf("Trace: %+v\n", res.Request.TraceInfo())
}
```

---

## Основные возможности

- Поддержка всех HTTP‑методов (GET/POST/PUT/PATCH/DELETE/HEAD/OPTIONS)  
- Контекст и отмена (`WithContext`)  
- Повтор запросов с backoff (`SetRetryCount`, `SetRetryWaitTime`)  
- Лимит размера ответа (`SetMaxResponseBytes`)  
- Потоковая запись ответа (`SetOutput(io.Writer)`)  
- Базовая трассировка (`Start`, `FirstByte`, `End`, `Err`)  
- Пул клиентов (round‑robin)  
- Тесты и бенчмарки

---

## Что было доработано и почему

| Направление | Изменение | Зачем |
|---|---|---|
| **Транспорт** | Выделены два пути: быстрый через Fiber (`fiberBufferOnce`) и fallback на `net/http` | Держим производительность на типовых кейсах и устойчивость для `io.Reader` |
| **Конфиг вызова** | Конструктор `newHTTPCall(ctx, method, url, hdrs, body, out, limit, timeout, trace)` | Единый путь сборки параметров, аккуратная работа с контекстом и лимитами |
| **Ошибки** | `ErrResponseTooLarge`, `ErrRetryableStatus` | Читабельная обработка лимитов и ретраев |
| **Пул** | `ClientPool` с round‑robin | Простое масштабирование параллельности без блокировок на пути запроса |
| **Бенчи** | Набор сценариев (small/large/stream/retry/parallel) | Объективное сравнение с Resty и оценка собственных оптимизаций |
| **Потоковая запись** | `SetOutput(io.Writer)` | Позволяет не держать большие ответы в памяти |
| **Потокобезопасность** | Request — «на один вызов», клиент и пул — безопасны | Нет смысла делить один `Request` между горутинами; защита нужна только для трассировки и freeze-настроек |

---

## 🧩 Потокобезопасность

### Что потокобезопасно

- **Клиент (`Client`)** и **пул (`ClientPool`)** полностью потокобезопасны.  

- Каждый `c.R()` / `p.R()` создаёт **новый независимый `Request`**, безопасный для изоляции вызовов:

  ```go
  go func() { _, _ = c.R().Get(url1) }()
  go func() { _, _ = c.R().Get(url2) }()
  ```

---

### Что **не** потокобезопасно (намеренно)

`Request` — объект конфигурации **на один вызов**, аналог `resty.Request`:

```go
r := c.R().SetHeader("A", "B")
go r.Get(url1)
go r.Get(url2) // ❌ гонка
```

---

### Как безопасно работать с `Request`

#### ✅ Вариант 1. Независимые запросы

```go
go func() { _, _ = c.R().SetHeader("A", "B").Get(url1) }()
go func() { _, _ = c.R().SetHeader("A", "B").Get(url2) }()
```

#### ✅ Вариант 2. Freeze()

```go
base := c.R().SetHeader("Authorization", "Bearer token").Freeze()
go func() { _, _ = base.Get(url1) }()
go func() { _, _ = base.Get(url2) }()
```

#### ✅ Вариант 3. Clone()

```go
base := c.R().SetHeader("Authorization", "Bearer token").Freeze()

go func() {
  r := base.Clone().SetQueryParam("user", "123")
  _, _ = r.Get(url1)
}()
go func() {
  r := base.Clone().SetQueryParam("user", "456")
  _, _ = r.Get(url2)
}()
```

---

### Почему не сделать Request полностью потокобезопасным

- Полная синхронизация всех сеттеров и `execute()` добавила бы **+15–25 % аллокаций**  
  и замедлила бы клиент на **5–10 %**.  
- В 99 % кейсов `Request` используется для одного вызова,  
  поэтому многопоточность решается архитектурно (`Freeze`, `Clone`) без избыточных локов.

---

## Бенчмарки

### 1) Сравнение: Resty vs Fiber Client (этот проект)

| Сценарий | Resty (ns/op, B/op, allocs) | Fiber (ns/op, B/op, allocs) | Δ Время | Δ Память | Δ Allocs |
|---|---:|---:|---:|---:|---:|
| **Small JSON** | 33 260 / 9 359 / 92 | **31 087 / 7 200 / 90** | **−6.5 %** | **−23.1 %** | **−2.2 %** |
| **Large 2 MiB** | 1 077 835 / 12 745 863 / 150 | **376 854 / 8 420 701 / 120** | **−65.0 % (≈2.9×)** | **−33.9 %** | **−20.0 %** |
| **Stream 8 MiB** | 792 842 / 7 860 / 88 | **797 857 / 6 786 / 84** | ≈ паритет (−0.6 %) | **−13.7 %** | **−4.5 %** |
| **Context cancel** | 11 081 609 / 22 025 / 139 | **10 678 147 / 18 317 / 125** | **−3.6 %** | **−16.8 %** | **−10.1 %** |
| **Retry 5xx→200*** | 33 254 / 8 515 / 86 | **29 736 / 6 355 / 85** | **−10.6 %** | **−25.4 %** | **−1.2 %** |

\* У Resty в этом кейсе «no-retry» как baseline; у Fiber включены ретраи — сравнение на скорость одного запроса.

> 💡 **Вывод:** на маленьких телах — стабильное преимущество по времени и памяти;  
> на больших — ~3× быстрее и заметно меньше аллокаций. В стриминге — паритет по времени, при этом меньше B/op и allocs.

### 2) Влияние реюза `http.Client` внутри fallback (до/после)

Внутренний fallback путь (`doHTTP`) переведён на единый `*http.Client` c keep‑alive вместо пересоздания клиента на каждый запрос.  
Это почти не влияет на «буферные» кейсы (мы чаще идём через Fiber), но улучшает **stream** и **cancel** сценарии.

| Benchmark (fallback-пути) | До реюза http.Client | После реюза http.Client | Изменение |
|---|---:|---:|---|
| Stream 8 MiB | ~0.82 ms, ~7.1–7.2 KB | **~0.79–0.81 ms, ~6.7–7.0 KB** | −3–4% по времени, −1–2 alloc |
| Context cancel | ~10.68–10.71 ms | **~10.60–10.66 ms** | −0.5–1% по времени |
| Small JSON | ~29–30 µs | **~29–30 µs** | без изменений (Fiber-путь) |
| Large 2 MiB | ~0.36–0.37 ms | **~0.37–0.41 ms** | в пределах шума/сервера; основным путём остаётся Fiber |

> TL;DR: реюз клиента полезен в «долго текущих» или отменяемых потоковых запросах; на типичных буферных чтениях путь через Fiber остаётся основным и самым быстрым.

---

## Тесты

В проекте есть юнит‑тесты для клиента и пула, а также бенч‑набор.

```bash
# все тесты
go test ./... -v

# с проверкой гонок
go test ./... -race

# покрытие
go test ./... -cover
```

---


## Итог

Проект демонстрирует:
    •    работу с HTTP, context, io и конкурентными примитивами Go;
    •    продуманное проектирование API и разделение пакетов;
    •    внимание к производительности и измерениям (bench, allocs, SetBytes);
    •    системный подход к тестированию и отладке (httptest, -race, trace).

В итоге получился лёгкий и расширяемый клиент, близкий по удобству к Resty,
но более быстрый и оптимизированный под реальные нагрузки.

