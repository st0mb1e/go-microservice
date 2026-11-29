# Микросервис управления пользователями

Домашнее задание № 2 по курсу «Высоконагруженные системы». Go, Gorilla Mux, Prometheus и S3-совместимое хранилище MinIO.

## Запуск

```sh
docker compose up --build -d --wait
curl -fsS http://127.0.0.1:8080/api/integration/status
```

Если порт 8080 занят, задайте `export HTTP_PORT=18080` перед запуском и используйте этот порт для запросов с хоста. Консоль MinIO доступна на `http://127.0.0.1:9001`. Учётные данные локального стенда — `users-local` и `users-local-password`. Compose собирает MinIO из закреплённого официального релиза.

Для запуска Go-процесса с хоста поднимите хранилище командой `docker compose up --build -d --wait minio` и выполните `go run .` с Go 1.26 или новее. Команды ниже проверяют сборку, гонки и статические ошибки.

```sh
go build -o users-api .
go test -race ./...
go vet ./...
```

## HTTP API

| Метод и маршрут | Результат |
| --- | --- |
| `GET /api/users` | `200`, массив пользователей по возрастанию ID |
| `GET /api/users/{id}` | `200`, пользователь по ID |
| `POST /api/users` | `201`, созданный пользователь и заголовок `Location` |
| `PUT /api/users/{id}` | `200`, обновлённый пользователь |
| `DELETE /api/users/{id}` | `204`, пустое тело |
| `GET /api/integration/status` | `200`, доступный бакет или `503` при отказе S3 |
| `GET /healthz` | `200`, HTTP-процесс отвечает |
| `GET /metrics` | Метрики для Prometheus |

```sh
base="http://127.0.0.1:${HTTP_PORT:-8080}"
curl -i -X POST "$base/api/users" -H 'Content-Type: application/json' \
  -d '{"name":"Ada","email":"ada@example.test"}'
```

POST и PUT принимают JSON с `name` и `email`. Сервис назначает ID при создании и берёт ID из маршрута при обновлении. Пустое имя, некорректный email, повреждённый JSON и неположительный ID дают `400`. Для отсутствующей записи возвращается `404`, для тела свыше 8 КиБ — `413`.

## MinIO и асинхронные операции

Учебное хранилище пользователей использует `map` под `sync.RWMutex`. Перезапуск API сбрасывает пользователей. Том MinIO сохраняет опубликованные события.

После успешного POST, PUT или DELETE пул из четырёх goroutines записывает аудит в stdout и в `audit/` бакета `user-events`. Уведомление доставляется отдельным JSON-объектом в `notifications/`. Если задан `NOTIFICATION_WEBHOOK_URL`, сервис отправляет уведомление туда через HTTP POST с заголовком `Idempotency-Key`. Событие содержит ID, действие и время, достаточно для проверки интеграции через консоль MinIO. Ошибки валидации и интеграции журналируются асинхронно.

Очередь вмещает 512 задач. При переполнении ответ CRUD сохраняет свой статус, а счётчик `user_async_operations_total{outcome="dropped"}` отражает пропуск. Сбой доставки отражается в журнале и в `outcome="error"`. При SIGTERM сервис завершает HTTP-запросы и даёт очереди до восьми секунд на обработку.

Для запуска с другим S3 задайте `S3_ENDPOINT` как `host[:port]`, `S3_BUCKET`, `S3_REGION`, `S3_TLS`, `S3_ACCESS_KEY` и `S3_SECRET_KEY`. Например, для Yandex Object Storage используются `storage.yandexcloud.net`, регион `ru-central1` и TLS. У сервисного аккаунта должен быть доступ к существующему бакету и записи объектов. [Настройки S3 для Yandex Object Storage](https://yandex.cloud/en/docs/storage/tools/s3cmd)

## Метрики и лимит

Token bucket пополняется со скоростью 1000 запросов/с и хранит до 5000 токенов. Исчерпание запаса даёт `429` с `Retry-After: 1`. HTTP-метрики включают эти ответы. Пути в метках используют шаблон маршрута, например `/api/users/{id}`.

Эти запросы PromQL показывают успешный RPS, p99 и частоту ошибок по статусу.

```promql
sum(rate(http_requests_total{status=~"2.."}[1m]))
histogram_quantile(0.99, sum by (le) (rate(http_request_duration_seconds_bucket{status=~"2.."}[1m])))
sum by (status) (rate(http_request_errors_total[1m]))
```

## Нагрузочный тест

Команды добавляют 10 учебных записей в свежий экземпляр и собирают образ wrk.

```sh
base="http://127.0.0.1:${HTTP_PORT:-8080}"
for n in $(seq 1 10); do
  curl -fsS -X POST "$base/api/users" -H 'Content-Type: application/json' \
    -d "{\"name\":\"Load user $n\",\"email\":\"load$n@example.test\"}"
done
docker compose --profile benchmark build wrk
```

Дайте корзине токенов пять секунд простоя перед замером. Контейнер wrk использует сетевое пространство API, поэтому тест обращается к порту 8080 внутри Docker.

```sh
docker compose run --rm --no-deps -T wrk -t12 -c500 -d60s --latency \
  -s /wrk-paced.lua http://localhost:8080/api/users
docker compose run --rm --no-deps -T wrk -t12 -c500 -d60s --latency \
  http://localhost:8080/api/users
```

В первом прогоне Lua добавляет паузу перед отправкой очередного запроса по соединению. Он позволяет использовать часть burst и измерить успешную обработку чуть выше 1000 RPS в течение минуты. Полная корзина даёт теоретический потолок около 1083 успешных RPS за 60 секунд. Второй прогон подаёт запросы на максимальной скорости и показывает срабатывание лимита. Общий RPS wrk включает полученные HTTP-ошибки. [Документация wrk о функции delay](https://github.com/wg/wrk/blob/master/SCRIPTING)

Фактические замеры, снимки вывода и сравнение Go, Java, Quarkus и Rust находятся в [отчёте](report/Report.docx). Вывод обоих прогонов доступен в каталоге `report/`.
