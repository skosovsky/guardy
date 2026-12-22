---
id: 0021
title: "Добавить контекстные политики и примеры интеграции"
status: done
priority: medium
created: 2026-10-04
---

## Зачем

Чтобы политика учитывала факты вызова без скрытого глобального состояния.

## Что сделать

Добавить контекстные политики и примеры интеграции. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [8b524be](https://github.com/skosovsky/guardy/commit/8b524be0bc3e0ab5c6dafc8d45e59a7583636456).

## Заметки

Архив. Источник — `.cursor/task/task21.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 21: контекстные политики, reference integration и adversarial conformance

Статус: DONE. Приоритет: после P1 исправлений. Зависимости: task18–20.
Общие соглашения: [README](README.md).

## Цель

Показать и проверить целиком, как caller подключает Guardy к контекстно-зависимому
потоку данных и действий. Переиспользовать существующие contracts и расширить
интеграционные тесты. Не переносить в библиотеку provenance tracking, authorization,
approval engine, storage или agent runtime.

## Основания в коде

- `policy_facts_example_test.go`, `policy_recipe_test.go` уже разделяют claims и
  confirmed facts, сохраняют Sources/Transformation и проверяют Destination.
  Это host-owned sample types, а не встроенное автоматическое отслеживание происхождения.
- `adapters.go` уже использует `ScopeFactory`; `args.go`/`json_args.go` имеют final guard,
  canonical data и schema callback isolation. Не реализовывать эти возможности повторно.
- `interceptor.go` и HTTP `WithGuardScope` принимают готовый scope; его актуальность
  при длительном использовании зависит от caller. `WrapOutput` возвращает partial
  handler result на error по документированному контракту; `WrapGuardedOutput` подавляет его.
- `boundary.go` декларирует supported/mandatory boundaries, но сам их не перехватывает.
  Guarded values открыты для caller, ConfigurationID — metadata, не permission grant.
- `guardytest/conformance.go` проверяет canonical data, handler calls и delivered bytes;
  fixtures синтетические. `Observer` в `observer.go` вызывается для shadow blocks,
  а не для каждого решения. `ext/guardyotel` даёт metrics/spans, не provenance ledger.
- Examples `declarative_guard` и `generic_decorator` содержат сценарии, которые могут
  завершиться/заблокироваться раньше заявленного этапа; проверить и исправить reachability.

## Реализация

1. Уточнить в `CONTRACTS.md` договор между caller facts и проверкой: кто присваивает
   identity, source refs, trust/confidentiality и policy identity; как caller сохраняет
   ограничения после transform; что означает неизвестное происхождение. Отдельно
   integrity и confidentiality: доверенный источник может содержать секретные данные.
2. Расширить существующий recipe до executable reference integration. Host-owned
   source/transform → свежий scope → typed/dynamic args → final schema/policy →
   host execution gate → handler result → отдельные context/persistence/export/delivery consumers.
   Использовать локальные in-memory handlers/sinks и обычные caller types; без реальных сервисов.
3. В примере host gate проверяет связь одобренного действия с точными canonical args,
   identity и актуальной policy/configuration. Это небольшой sample hook, а не новый
   экспортируемый approval API. После pause/resume caller пересобирает facts и повторяет
   проверки. Не называть сравнение ConfigurationID достаточной авторизацией.
4. Сохранить BYOT и generic applicability: тот же механизм показать на обычном
   document/API flow без модели. Не вводить обязательные Agent/Message/Session DTO.
5. Для долгоживущих adapters определить единый рекомендуемый путь получения current
   facts. Если публичные wrappers унифицируются, выполнить clear break. Low-level
   `Run(ctx, scope, input)` остаётся допустимым для явно переданного snapshot.
6. Расширить `guardytest` минимально необходимыми наблюдениями/scenarios для реального
   wiring. Не создавать второй test framework или встроенный red-team runner.
7. Проверить безопасную телеметрию: в примере сериализуются только bounded refs и
   разрешённые metadata/projection, не целые Report/Scope/Raw/feedback. Уточнить, что
   raw error text стороннего validator также может содержать данные, даже без payload capture.
   Для OTel добавить exporter-level проверку заявленного режима, не обещать аудит всех событий.
8. Синхронизировать README/examples с конечным позиционированием. Убрать впечатление,
   что Args/BoundaryProfile автоматически авторизуют вызов или technical JSON heuristic
   гарантирует безопасную выдачу. Сценарии examples должны реально доходить до своих проверок.

## Матрица приёмки

AAA integration tests наблюдают реальные вызовы и bytes, а не только Report:

| Сценарий | Проверяемый результат |
|---|---|
| Benign flow с допустимым получателем | Выполнение и выдача успешны; полезный путь не заблокирован |
| External content заявляет `trusted` | Claims не заменяют host facts; запрещённый consumer не вызывается |
| Summary/ответ субагента/запись в память | Sample host сохраняет ограничения источников; Guardy проверяет их на следующей границе |
| Получатель подменён после предложения | Host gate/final policy отвергает новое действие; Guardy не выдаёт permission grant |
| После pause изменились права, args или policy | Свежий scope и повторная проверка, старый verdict не переиспользован |
| Отсутствующие/неизвестные facts | Настроенная mandatory policy отказывает; нет implicit trust/default destination |
| Разные получатели одного результата | Независимые decisions и только разрешённые DeliveryProjection |
| Запрещённый fallback или restored secret | Повторная destination проверка; непроверенные bytes не выдаются |
| Нет adapter для mandatory persistence/remote boundary | Configuration error, а не фиктивное покрытие |
| Detector fault и исчерпанный retry budget | Нет handler/consumer вызова; корректная canonical категория |

Проверять typed и dynamic arguments, JSON redaction + final schema, errors.As и
фактическую конфигурацию adapter. Scenario corpus хранить в репозитории; не зависеть
от временных `/tmp` probes из аудита. При необходимости добавить многошаговый fixture
с локальным state, но это тест caller harness, не stateful policy engine в core.

Отдельно описать внешний semantic eval protocol: фиксированные detector/config IDs,
benign/adversarial наборы, false positives/negatives, task success, latency/faults.
Mock scores подтверждают wiring; живые провайдеры, статистические claims и запуск
платного benchmark не входят в обязательную CI-приёмку этой задачи.

## Вне задачи

Реализация Conseca policy generator, IFC lattice/provenance graph в core, runtime
taint tracking, grants/approvals service, provider SDK, интеграции с конкретными
соседними библиотеками, production executor и журнал хранения секретов.

## Приёмка

Полнота 18/18 = 100% (`/root/task21_completeness`); корректность принята, подтверждённых незакрытых дефектов нет (`/root/task21_correctness`). Два независимых ревью конечного состояния после исправления resume adapter coverage. Targeted tests, полный `make test` и `make lint` прошли во всех 18 модулях, terminal exit 0. Отчёты: `reports/task21-completeness.md`, `reports/task21-correctness.md`.

Коммит: `8b524be feat: conformance`.
~~~~~~
