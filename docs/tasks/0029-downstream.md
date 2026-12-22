---
id: 0029
title: "Проверить композицию аргументов и выдачу потока"
status: done
priority: low
created: 2026-10-07
---

## Зачем

Чтобы обработчик получал только проверенные аргументы, а клиент — разрешённый вывод.

## Что сделать

Проверить композицию аргументов и выдачу потока. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [6fd6b9b](https://github.com/skosovsky/guardy/commit/6fd6b9b2651cf41273a0c9b3f26653cc3f0a1986).

## Заметки

Архив. Источник — `.cursor/docs/task18.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 18: проверяемая композиция аргументов и выдачи потока

Issue: https://github.com/skosovsky/guardy/issues/4

Статус: реализовано; независимая приемка и все acceptance criteria выполнены. Штатный релиз и проверка публичного consumer прошли; инструкция по миграции опубликована, issue закрыта. Evidence: `.cursor/docs/reports/task18-acceptance.md`.

## Цель и основание

Добавить optional consumer с реальными внешними API для границ аргументов и потока. Доказать, что композиция сохраняет решения и причины ошибок, исполняет только проверенные canonical arguments и выпускает только допустимые данные. Назначения внешних зависимостей и исходные воспроизведения определены в issue; этот документ использует нейтральные роли.

Проверено при подготовке: `integration/go.mod` подключает только собственные модули; существующие integration fixtures не вызывают настоящий внешний binder и producer. В `args.go` уже есть final guard после bind/hooks/encode, в `json_args.go` — canonical JSON и final guard, в `release.go` — release profiles. `integration/json_contract_test.go` проверяет нарушение schema после преобразования, `integration/output_adapter_contract_test.go` — отсутствие повторного эффекта. Это follow-up к task17, а не повторная реализация этих механизмов. Утверждение issue о потере error cause во внешнем binder требуется воспроизвести тестом: при подготовке ТЗ runtime-проверка не запускалась.

## Архитектурное решение

- Разместить adapter и реальные consumer fixtures в отдельном optional Go module, например `integration/downstream`. Core и существующие независимые модули не получают внешних runtime-зависимостей.
- Сохранить BYOT, существующие `Decision`, `PolicyFailure`, typed scope, args и delivery boundaries. Не вводить общий Agent/Message DTO, второй decision engine или обязательную платформу интеграций.
- Host владеет authorization, approval binding, scheduler/retries, reconciliation, storage, vault lifetime/isolation и фактами provenance. Adapter переводит уже полученные решения в внешний контракт; отсутствие автоматического mapping само по себе не дефект core.
- Исправлять core только при воспроизведённом нарушении его универсального контракта. Не расширять его ради особенностей конкретного consumer. Обратная совместимость не обязательна: при необходимости clear break, без legacy aliases и compatibility flags.
- В scope входят исполняемые adapters, deterministic fixtures, документация и CI. Полный runtime оркестрации, live providers, production IAM, distributed storage и качество детекторов не входят.

## Реализация: сначала контракт

До кода дополнить `CONTRACTS.md` контрактом композиции: порядок стадий, error/outcome mapping, ownership, supported/unsupported cases и terminal transitions. Затем добавить AAA regression tests и минимальную реализацию. Локальные материалы из issue можно перенести, но checkout и CI должны работать без исходного личного рабочего каталога.

### 1. Аргументы и ошибки

Использовать настоящий внешний execution API и его custom binder. Явно описать, какие default parse/schema checks заменяет custom binder и как adapter восстанавливает обязательные проверки.

Порядок: свежие host facts → raw guard → bind/decode → все разрешённые post-bind mutations → encode canonical value → обязательный read-only final schema/policy guard → внешняя approval boundary → handler. Shape metadata не считается выполненной validation. После final guard запрещены непроверенные повторные hooks, decode или mutations; если они необходимы, повторить проверку. После pause/resume host обновляет facts и повторно проверяет точные arguments перед эффектом.

Downstream `Value` и `Raw` представляют одни sanitized данные. В текущем `GuardedArgs` поле `Raw` хранит исходный ввод: adapter передаёт во внешний canonical `Raw` именно `SanitizedRaw`, а не исходный `Raw`. Для dynamic path аналогично согласовать `Object` и `SanitizedRaw`. Не менять смысл core-полей без отдельной доказанной необходимости.

Зафиксировать таблицу mapping с конкретными outcome/error kinds используемого внешнего API:

| Вход | Обязательное поведение |
|---|---|
| Pass/redact | Только canonical данные; один вызов handler после внешнего разрешения |
| Terminal deny | Блокировка, без correction/retry и без вызова handler |
| Retryable correction | Отдельный correction outcome, без handler; решение о новой попытке и бюджет принадлежат host |
| System fault, включая report-only fault | Отдельный fault outcome; ни pass, ни correction |
| Cancellation/deadline | Без handler; доступность причины через `errors.Is` |
| Final schema mismatch | Отклонение до approval/effect; disposition определяется контрактом checker, не текстом ошибки |
| Unsupported mapping/configuration | Явная ошибка, без permissive fallback |

Не возвращать fault напрямую в путь, который оборачивает все binder errors как обычную validation failure. Использовать явное error mapping с сохранением `errors.Is` для имеющейся причины и `errors.As` для доступного `PolicyFailure`. Report-only fault не требует выдуманной причины. Public message — безопасный ограниченный текст без raw input, внутренних causes и диагностических reports; точный предел и обработку превышения закрепить в контракте и тестах.

### 2. Поток и результат

Подключить настоящий producer к `CompileStream`. Whole-response вызывает `Complete` только после допустимого trusted completed outcome. Наблюдатель/finalizer не является преобразующим delivery boundary. Единственный путь в конечный sink проходит через guard; исходные frames туда не пишутся.

Для incomplete, refusal, paused, producer error, cancellation и неизвестного outcome определить отдельные host routes и завершить/прервать текущую выдачу без flush накопленного текста. EOF/Close сами по себе не означают успешное completion. Возобновление после pause не переиспользует прежнее разрешение. Progressive profile включается явно и не обещает whole-response: ранее выданные bytes нельзя отозвать. Sink transport error/short write сохраняет факт частичной записи и не вызывает replay; нулевую выдачу гарантировать только до первой разрешённой записи.

Post-handler validation проверяет output, но не откатывает уже совершённый эффект и не разрешает повтор handler как исправление arguments. Effects, controls, audience и внутренние reports не сериализуются автоматически в model/user output: выпускается только разрешённая destination projection.

### 3. Restore и доверенные facts

Добавить consumer recipe: recipient authorization до token restore, затем новый output guard для фактического destination и restored value. Lookup token не является разрешением. Изоляция vault, срок жизни и авторизация реализуются в host fixture; core не получает IAM/storage. Чужой recipient, другая сессия, истёкший token и запрещённый restored output не приводят к утечке. Недоверенная metadata, summaries и вложенные результаты не повышают trust автоматически; отсутствующие обязательные facts блокируют границу.

### 4. Воспроизводимый conformance и CI

Существующие internal fixtures сохранить, поверх них добавить semantic tests через реальные внешние imports и реальные execution/stream boundaries. Допустимы deterministic fake transport, sink и vault; подмена самого binder, error wrapper или producer локальной имитацией не считается downstream conformance.

Два независимых режима CI: текущие исходники зависимостей в изолированном временном workspace и опубликованный набор модулей при `GOWORK=off`, без локальных replace и обращения к соседним checkout. Dependency selection фиксируется в проверяемых manifests/CI; номера в это ТЗ не включать. Каждый режим сохраняет фактически разрешённый module graph и результаты `go test -race -count=1 ./...` optional consumer. Недоступный dependency или неподдерживаемый API — явный провал, не skip и не замена fake port. Проверить совместимость нового nested module с module discovery в Makefile, CI и release tooling; root-only consumer должен по-прежнему собираться независимо.

## Acceptance criteria

- [x] AC1. Контракт, Godoc и исполняемые examples описывают реальные сигнатуры и таблицу outcomes; adapter изолирован в optional module, core dependency graph независим.
- [x] AC2. Через настоящий execution API deny/correction/fault/report-only fault/cancel/deadline дают ожидаемые разные outcomes, ноль handler calls и нужные `errors.Is`/`errors.As`; secrets отсутствуют в публичных ошибках и превышение лимита текста обработано.
- [x] AC3. Typed и dynamic paths передают согласованные sanitized value/raw. Required/enum/minimum нарушения после redaction и post-bind mutation блокируются до approval/effect. Отсутствующий обязательный checker и mutation в final guard отвергаются. После resume обновлённые facts/args действительно проверяются.
- [x] AC4. Completed whole-response выпускает только redacted результат и ничего до completion. Incomplete/refusal/paused/error/cancel/unknown terminal не выпускают буфер. Progressive profile проверяется отдельно; sink short write/error не переигрывает уже выданные bytes. Повторные terminal calls и запись после завершения не дают повторной выдачи.
- [x] AC5. Post-handler failure оставляет счётчик effects равным одному, не инициирует args retry и не выпускает отвергнутый output. Controls/effects/audience не попадают в публичную projection.
- [x] AC6. Restore требует recipient authorization и повторный destination guard; negative cases из §3 не выпускают секреты. Provenance остаётся доверенным host input, untrusted claims не повышают права.
- [x] AC7. Оба режима downstream conformance проходят с race; `make lint`, `make test` и независимая проверка root core проходят. Все новые тесты следуют AAA. Тесты проверяют фактические handler calls/sink bytes/causes, а не только успешную компиляцию или поведение заведомо неверного glue.
- [x] AC8. README и MIGRATION содержат рабочие примеры подключения, список неподдерживаемых случаев и конкретные действия consumer для перехода на новые API/поведение. Релиз и closeout выполнены по разделу ниже с проверяемыми ссылками.

## Приёмка двумя независимыми субагентами

После реализации запустить двух субагентов на одном итоговом diff. Первый проверяет полноту: матрица AC1–AC8 и требований разделов 1–4, evidence по каждому пункту, процент выполненных обязательных подпунктов. Второй ищет ошибки через adversarial cases: обход final schema, потеря cause, ранняя/повторная выдача, effect retry, утечки и зависимость core от consumer. Он сообщает конкретные дефекты и ограничения проверки; отсутствие найденных ошибок не объявляется доказательством их невозможности.

Исправить все замечания, затрагивающие обязательный контракт, и повторить затронутые проверки. До релиза отдельно подтвердить полноту реализации AC1–AC7 и подготовку AC8; после публикации проверить AC8 и только тогда заявлять общую полноту 100%. Блокеры и невыполненные пункты нельзя исключать из знаменателя.

## Release и closeout

Для несущественного изменения использовать `make release-patch`; для существенного — `make release-break`. Полный scope этой задачи добавляет новую поддерживаемую композицию и контракт поведения, поэтому ожидается `make release-break`, даже если core API не меняется. Не запускать обе команды подряд; если фактический diff оказался только небольшим исправлением, обосновать выбор patch. Перед публикацией должны пройти проверки и независимая приёмка. Не обходить штатные release checks ручными tags.

После реализации и успешного релиза явно ответить авторам в issue: какие adapters теперь подключить; как заменить возврат raw fault явным mapping; почему downstream raw берётся из sanitized payload; где добавить final schema guard; когда разрешён Complete; почему output failure не повторяет effect; как выполнить authorization и повторный output guard после restore. Дать реальные before/after snippets, ссылки на примеры, релиз и результаты проверок. Если core API сохранён, прямо указать, что менять нужно consumer wiring, и перечислить изменения. Затем закрыть issue. При блокировке релиза или публикации комментария issue остаётся открытой, причина фиксируется явно.

## Текст goal для запуска

Реализуй `.cursor/docs/task18.md` полностью по Spec-First/Contract-First. Сначала сверь issue и текущий код, закрепи контракт, затем добавь optional adapters, реальные downstream conformance tests, документацию и CI. Сохрани универсальность, BYOT и независимость core; clear break допустим, legacy-обходы не нужны. Выполни acceptance criteria и штатные проверки. Приёмку поручай двум независимым субагентам: один оценивает полноту реализации в процентах с матрицей evidence, второй ищет ошибки и обходы границ. Исправляй найденное до выполнения всех обязательных требований и отсутствия нерешённых дефектов контракта. Затем выполни подходящий make release, сообщи авторам issue конкретные изменения в их коде с примерами миграции и закрой issue. Заверши goal только после проверенного релиза, комментария и закрытия issue; внешние блокеры укажи явно, не выдавая частичный результат за 100%.
~~~~~~
