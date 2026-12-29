# tzod-go

Перенос игры [Tank: Zone of Death](https://github.com/les-sosna/tzod) на Go с сетевой игрой.
План, состояние и решения: [PLAN.md](PLAN.md). Лицензия: GPL v3.

## Играть

```bash
go run ./cmd/tzod
```

| Действие | Клавиши |
|---|---|
| Ехать | WASD или стрелки |
| Целиться и стрелять | мышь, левая кнопка или пробел |
| Взять оружие вместо своего | E или правая кнопка |
| Фары ночью | F |
| Чат, очки, пауза | T, Tab, Esc |
| Полный экран, отладка | F11, F3 |

## Сервер

Для игры по локальной сети:

```bash
go run ./cmd/tzod-server -addr :8080 -maps dm2,dm3 -bots 3
```

Моды и сценарии на Lua: `-script мод.lua` и `-scenario "campaign/Battle City.lua"`.

## Браузер

```bash
tools/web.sh
```

```bash
go run ./cmd/tzod-server -web bin/web
```

Затем откройте http://localhost:8080.

## Проверки

```bash
go test -race ./...
```
