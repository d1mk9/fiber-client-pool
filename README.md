# fiber-client-pool

HTTP-клиентский пул на базе **Fiber Client** с интерфейсом в стиле **Resty**.  

## Установка

```bash
go get github.com/yourrepo/fiber-client-pool
```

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
    fmt.Println(err, res)
    fmt.Println(res.Request.TraceInfo())

    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("Status:", res.StatusCode)
    fmt.Println("Body:", res.String())
    fmt.Println("Content-Type:", res.Header("Content-Type"))
}
```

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
    // создаём пул клиентов (по умолчанию 8, таймаут 30 сек)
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

    // POST с JSON-телом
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

## Интерфейс

- `client.New(cfg)` — создать одиночный клиент  
- `pool.New(cfg)` — создать пул клиентов  
- `pool.R()` / `client.R()` — взять `Request`  
- `Request` (fluent API):
  - `.SetHeader(k, v string)`  
  - `.SetBody(any)` / `.SetJSON(any)` / `.SetBodyRaw([]byte, ct)`  
  - `.SetQueryParam(k, v string)` / `.SetQueryParams(map[string]string)`  
  - `.EnableTrace()`  
  - `.Get(url)` / `.Post(url)`  
- `Response`:
  - `.StatusCode`  
  - `.Body []byte`  
  - `.String()`  
  - `.Header(key string)`  
  - `.Request.TraceInfo()`  

## Отличия от Resty

- Использует **Fiber Client** внутри (а не net/http).  
- Поддержка пула клиентов (RR распределение).  
- Интерфейс максимально похож на Resty, но покрывает только основные методы (GET/POST, body, headers, trace).
- В отличие от resty, fiber client не требует явного закрытия. Метод Close() реализован для совместимости и единообразия — он всегда возвращает nil и ничего не делает.

## Трассировка (лайт)

В данной версии доступна **базовая трассировка** по каждому запросу:

- `Start` — время начала выполнения запроса
- `FirstByte` — время получения первого байта ответа
- `End` — время завершения чтения ответа
- `Err` — ошибка, если была

Включение трассировки и чтение информации:

```go
res, err := p.R().
    EnableTrace().
    Get("https://httpbin.org/get")
if err != nil {
    log.Fatal(err)
}
ti := res.Request.TraceInfo()
fmt.Printf("Start=%v FirstByte=%v End=%v Err=%v\n",
    ti.Start, ti.FirstByte, ti.End, ti.Err)
```

> Подробные стадии (DNS, TCP connect, TLS handshake) не собираются, т.к. в Fiber client/fasthttp нет httptrace.


## Тесты

В проекте есть юнит-тесты для клиента и пула.

Запуск всех тестов:

```bash
go test ./... -v
```

Проверка покрытия кода:

```bash
go test ./... -cover
```

Пример запуска только тестов для клиента:

```bash
go test ./pkg/client -v
```

Пример запуска только тестов для пула клиентов:

```bash
go test ./pkg/pool -v
```
