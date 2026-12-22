---
id: 0024
title: "Проверять конфигурацию и обязательные правила"
status: done
priority: medium
created: 2026-10-05
---

## Зачем

Чтобы неполная конфигурация не отключала обязательные проверки.

## Что сделать

Проверять конфигурацию и обязательные правила. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [dcc8b72](https://github.com/skosovsky/guardy/commit/dcc8b72624ad4a474ea6a46d4c791f0cfee01da6).

## Заметки

Архив. Источник — `.cursor/task/task24.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 24: проверяемая конфигурация и явные обязательные проверки данных

Статус: DONE. Приоритет: P2. База: `7e20839`.
Общие соглашения: [README](README.md). Equality согласовать с task23.

## Цель

Конфигурация, заявляющая обязательную проверку, должна либо собираться в реально
исполняемый pipeline, либо возвращать configuration error. Некорректные данные
GuardSpec не должны приводить к panic или молчаливому отключению ограничения.
Сохранить универсальные typed/dynamic args и возможность осознанной работы без схемы.

## Основания в текущем коде

- `build/compile.go:CompileStringGuard` возвращает error, но передаёт wordlist
  напрямую `ext.NewWordlistValidator`, который паникует на пустом/многословном token.
  Policy key передаётся в `NewScopeKey[any]`; пустой key тоже паникует.
- `LengthMax < 0` молча отключает rule из-за `if spec.LengthMax > 0`.
  `WithJSONSchema(nil/empty)` неотличим от отсутствующей option и пропускается.
  Fallback option без user channel сохраняется в config, но не применяется.
- `build:newEqualsPolicy` использует DeepEqual, а typed core policy использует `==`.
  Это разные контракты, которые нельзя объединить только по похожему имени.
- `args.go` уже содержит WithRequiredArgsFinalGuard, WithArgsFinalGuard и ShapeProvider.
  `json_args.go` уже содержит mandatory WithJSONArgsFinalGuard. Не создавать поверх
  них ещё один «strict agent» конструктор с дублирующим поведением.
- `JSONArgsSchemaFunc.ValidateJSONArgs` при nil Validate возвращает pass даже при
  заполненных ID/Metadata. Это допустимые metadata, но не доказательство enforcement.
- `internal/jsondoc.Bind` использует обычный encoding/json: неизвестные поля могут
  исчезнуть при bind, регистр имён нормализуется. Final schema видит уже canonical
  bytes и не может отвергнуть поле, потерянное при decode.
- Mandatory final configuration errors сейчас создаются через
  `streamConfigurationError` даже для args. Категория не должна зависеть от streaming.

## Конечный контракт и реализация

1. Определить error-returning compilation contract для declarative build и args.
   Проверять известные некорректные значения до создания validators: wordlist tokens,
   policy keys/kinds, отрицательные limits, явно переданную пустую/невалидную схему,
   противоречивые зависимые options. Ноль LengthMax может оставаться документированным
   отсутствием правила; отрицательное значение не означает «отключить».
2. Переиспользовать одну реализацию проверки wordlist, не копировать token regex в
   build. Если constructor должен возвращать error — изменить API clear break и
   обновить consumers; panic допустим только в явно обозначенном Must-пути.
   Не ловить произвольные panic из пользовательских options как «ошибку конфигурации».
3. Сделать отсутствие schema option отличимым от явно переданной пустой схемы.
   Пустая схема в bytes и валидная permissive JSON Schema `{}` — разные случаи;
   разрешённая caller permissive schema не должна отвергаться по «security preset».
4. Уточнить существующий required final guard contract и убрать дублирующие/неясные
   пути конфигурации. Mandatory отсутствие checker отвергается при compile;
   Shape/SchemaID/ConfigurationID сами по себе его не заменяют. Не обещать доказать
   качество либо наличие нужных правил внутри произвольного caller callback/pipeline.
5. Представить metadata и исполняемую проверку так, чтобы рекомендуемый API/примеры
   не выдавали metadata-only JSONArgsSchemaFunc за schema enforcement. Если интерфейсы
   объединяют разные обязанности — разделить их с clear break, сохранив BYOT.
   Не навязывать JSON Schema всем typed DTO, custom codecs или обычным flows без схемы.
6. На executable document/API примере показать композицию raw schema validation →
   bind/post-bind → canonical bytes → final schema/policy. Raw и final проверки
   решают разные задачи: ограничение исходной формы и проверка результата мутаций.
   Для exact-case/unknown-field требований использовать явно заданный schema contract,
   а не глобально менять семантику encoding/json для всех пользователей библиотеки.
7. Согласовать ошибки compilation без stream-specific coupling в args/build.
   Переиспользовать существующие canonical errors где применимо; не создавать большой
   configuration framework. Зафиксировать DeepEqual vs equality semantics в build
   либо унифицировать явно; не вводить случайные скрытые преобразования типов.

## Приёмка

- Table-driven AAA tests для каждой некорректной встроенной config: error без panic,
  pipeline не возвращается как пригодный к исполнению; безопасный диагностический
  код/путь поля не включает целиком schema, список секретов или policy values.
- Валидные empty GuardSpec, LengthMax=0 и explicit permissive schema работают
  согласно контракту; invalid negative/empty mandatory settings не молча игнорируются.
- Typed/dynamic args: missing required final checker отклоняется; schema metadata
  не засчитывается как проверка; полезные flows без обязательной схемы сохраняются.
- Интеграционный тест наблюдает handler: unknown property и case mismatch отвергаются
  raw schema; post-bind mutation проверяется final schema; изменение canonical bytes
  самим final guard остаётся fault; на любом отказе handler не вызывается.
- Сохранены exact numbers, duplicate-key rejection, schema callback isolation и
  предварительная проверка required scope всего pipeline.
- Пример обычного document/API flow и пример arguments используют тот же generic API.
  README/Godoc/examples обновлены, старые aliases/overlapping constructors удалены.
- Targeted checks, `make test`, `make lint` по всем модулям.

## Вне задачи

Agent-specific security presets, встроенный authorization/approval engine, автоматическая
генерация domain policy, обязательная зависимость core от ext/jsonschema, runtime
provenance tracking и обещание, что наличие schema предотвращает prompt injection.

## Результат

Safe ConfigurationError для build/args/wordlist; clear break constructor; единственный mandatory final option; checker/metadata split; явный PolicyAttributeDeepEqual; executable raw/final document/API schema composition. Полнота 100% (17/17), корректность: подтверждённых незакрытых ошибок нет. Полные test/lint PASS во всех 18 модулях. Независимые отчёты и логи в reports/task24-*.

Коммит: `dcc8b72 fix: guard configuration`.
~~~~~~
