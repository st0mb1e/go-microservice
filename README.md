# Микросервис управления пользователями на Go

Работу выполнил Ярцев Владислав.

Домашнее задание № 2 по курсу «Высоконагруженные системы».

## Запуск

Если порт 8080 занят, перед запуском можно указать другой, например `export HTTP_PORT=18080`.

```sh
docker compose up --build -d --wait
curl -fsS "http://127.0.0.1:${HTTP_PORT:-8080}/api/integration/status"
```

Консоль MinIO — `http://127.0.0.1:9001`. Логин и пароль по умолчанию — `users-local` и `users-local-password`.

Проверка гонок на Go 1.26+ — `go test -race ./...`.

## HTTP API

| Запрос | Ответ |
| --- | --- |
| `GET /api/users` | `200`, список пользователей |
| `GET /api/users/{id}` | `200`, пользователь по ID |
| `POST /api/users` | `201`, созданный пользователь и `Location` |
| `PUT /api/users/{id}` | `200`, обновлённый пользователь |
| `DELETE /api/users/{id}` | `204` |
| `GET /api/integration/status` | `200` при доступном бакете, `503` при сбое S3 |
| `GET /healthz` | `200`, HTTP-процесс отвечает |
| `GET /metrics` | Счётчики запросов и ошибок, гистограмма задержек для Prometheus |

`POST` и `PUT` принимают JSON вида `{"name":"Ada","email":"ada@example.test"}`. Ошибка ввода даёт `400`, запрос к отсутствующему пользователю — `404`, тело больше 8 КиБ — `413`.

## Хранение и лимит запросов

Сервис хранит пользователей в памяти до перезапуска API. В MinIO он асинхронно сохраняет аудит изменений в `user-events/audit/` и уведомления в `user-events/notifications/`. Если задан `NOTIFICATION_WEBHOOK_URL`, уведомления уходят на этот адрес.

Лимит — 1000 запросов в секунду с запасом до 5000 запросов на короткий всплеск. Когда запас исчерпан, API отвечает `429`.

## Нагрузочный тест

Минутный замер запускается на свежем экземпляре API после добавления 10 тестовых пользователей.

```sh
base="http://127.0.0.1:${HTTP_PORT:-8080}"
for n in $(seq 1 10); do
  curl -fsS -X POST "$base/api/users" -H 'Content-Type: application/json' \
    -d "{\"name\":\"Load user $n\",\"email\":\"load$n@example.test\"}"
done
docker compose --profile benchmark build wrk
sleep 5
docker compose run --rm --no-deps -T wrk -t12 -c500 -d60s --latency \
  -s /wrk-paced.lua http://localhost:8080/api/users
```

Прогон с паузами показал **1 040,42 запроса/с**, среднюю задержку **0,322 мс** и **0 ошибок**. Часть запросов в прогоне без пауз получила `429`. [Отчёт с результатами и скриншотами](report/Report.docx)
