---
id: 0017
title: "Зафиксировать правила потоковой выдачи"
status: done
priority: low
created: 2026-10-03
---

## Зачем

Чтобы ни один непроверенный фрагмент не достиг получателя.

## Что сделать

Зафиксировать правила потоковой выдачи. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [75839b3](https://github.com/skosovsky/guardy/commit/75839b3a8d9b108e296039ca0a02376a476d5e7a).

## Заметки

Архив. Источник — `.cursor/docs/task17.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 17: строгая выдача потока и проверяемые границы данных guardy

Источник: https://github.com/skosovsky/guardy/issues/3

Статус: реализация и приёмка завершены 4 октября 2026. Все исходные требования сохранены;
историческая матрица полноты и независимый аудит сохранены в `.cursor/docs/reports/`.
Эти отчёты относятся к состоянию до последующего обновления Go и зависимостей.
Release и closeout подготовлены в `.cursor/docs/reports/release-closeout.md`, но не опубликованы.

## 1. Цель и архитектурные границы

Закрыть GRD-001, GRD-002 и GRD-003: отделить получение потока от необратимой выдачи, передавать host-owned policy facts через существующий typed scope, обеспечить проверяемую композицию аргументов и каналов результата. Исправить четыре воспроизведённых P1-дефекта из §7.

Guardy остаётся самостоятельной generic-библиотекой проверки и преобразования данных. BYOT и Pipeline[T] применимы к API payload, batch transformer и произвольному producer/consumer без агента, модели, UI или recorder.

Обратную совместимость не сохранять: clear break. Удалить старые сигнатуры, aliases, дублирующие DTO и обходные пути, если они противоречат новому контракту. Не создавать compatibility flags и параллельную legacy-реализацию. Указания issue об additive-only API и обязательном сохранении прежних wrappers заменены этим решением пользователя. Рабочие алгоритмы переиспользовать: clear break не требует переписывать корректный код.

Границы ответственности:

- Core владеет data validation, redaction, canonical decisions и release semantics. Не вводить второй policy engine, decision type, обязательный Message или универсальный provenance graph.
- Caller владеет identity, trust taxonomy, классификацией, destination policy, declassification, актуальностью metadata, retry budgets и исполнением workflow.
- Authorization, approval grants и их binding к действию, sandbox, network controls, UI, deployment, storage/retention и forensic storage принадлежат приложению/инфраструктуре.
- Optional integration adapters допустимы отдельно от core. Модуль интеграции может зависеть от обеих сторон; core не импортирует runtime, provider или соседние cores. В API и примерах использовать нейтральные роли и локальные sample types.
- Не добавлять новый PII pipeline, универсальный injection classifier, scheduler, adapter generator, red-team platform или аудио/видео detector. Неподдерживаемые обязательные capabilities сообщать явно. Статистическое качество подключаемых detectors измеряет внешний eval runner.

## 2. Проверенное состояние кода

Исходники прочитаны перед составлением требований; номера строк относятся к состоянию до реализации. Перед работой сверить delta текущего HEAD. В таблице перечислены факты, а не новые требования.

| Область | Что уже есть | Что требуется |
|---|---|---|
| pipeline.go:299 | Fast → scoped policy → parallel read-only slow; reports и failures | Согласованность fault/deny/retry во всех границах, conformance |
| scope.go:82, scope.go:252 | ScopeKey[T], required scope, missing-fact checks | Optional recipe происхождения/назначения и fresh scope для invocation |
| args.go:100, decode.go:15 | Raw validation → decode → post-bind; GuardedArgs[T] | Final checks реально исполняемого значения, canonical bytes; ShapeProvider сейчас только metadata |
| json_args.go:113, json_args.go:207 | Dynamic object, schema callback, GuardedJSONArgs; копия map только верхнего уровня | Согласованность после hooks, изоляция вложенных данных и проверка результата мутаций |
| adapters.go:17, adapters.go:65, adapters.go:88 | Typed/dynamic wrappers и output wrapper; scope захвачен при создании | Request-local scope factory, channel-aware composition, mapping и conformance suite |
| guarded_output.go:99, guarded_output.go:189 | GuardDelivery, DeliverableValue, allowed kinds; fallback проверяется по kind | Проверка replacement/fallback по content policy назначения, безопасная сериализуемая проекция |
| stream.go:145, stream.go:332, stream.go:371 | Buffered writer, mutex, timeout; Close flush; overlap уже выданного output | Release profiles, trusted completion, stages, bounded pending state и terminal outcome |
| stream_splitter.go:18, stream_splitter.go:84 | Semantic и JSON-aware splitting, обработка UTF-8 | Переиспользовать splitter, проверить edge cases; framing не равен schema validation |
| decision.go, route.go:44 | Decision, PolicyFailure, Decision.Route и host retry policy | Исправить потерю disposition, проверить mapping без локального конкурентного routing |
| observer.go:8, guardytest/guardytest.go | Typed observer для shadow block, базовые helpers | Stream metadata/counters и reusable boundary fixtures |
| semantic.go, llm_judge.go, ext/jsonschema | Подключаемые semantic checks и schema validation | Раздельная приёмка deterministic/semantic checks; fault не pass |

Wrappers, validators и JSON splitter повторно не создавать. Если достаточно композиции, поставить adapter, example и тесты. Наличие Judge/Matcher не доказывает качество detector.

## 3. Contract-First и порядок реализации

Сначала зафиксировать Godoc и contract tests: inputs, results, state ownership, terminal transitions, ошибки и инварианты каждого изменяемого API. Имена новых сущностей ниже описывают семантику; итоговые сигнатуры должны быть минимальными и типизированными.

Порядок: подтверждённые дефекты → GRD-003 на reference handlers/consumers → GRD-001 для внешнего канала → GRD-002 для одного недоверенного источника. Приоритет условный: strict release нужен каналу без допустимой ранней выдачи; facts — границе с разным доверием; conformance — композиции typed/dynamic handlers и consumers. Не требовать от всех приложений включать все проверки.

До кода определить:

1. Единицу release; maximum input/unit/pending/output sizes и единицы измерения; lookbehind/lookahead; timeout policy. Лимит учитывает расширение после redaction.
2. Trusted completion/abort protocol; incomplete outcome; partial transport delivery; повторные terminal calls и Write после terminal.
3. Раздельные scopes для args, delivery и внешней authorization; обязательные metadata и совместимость их контракта; identity фактически применённой конфигурации.
4. Host declassification, отсутствие provenance, fallback и retry exhaustion. Конфигурация immutable, execution state request-local.

Для связи решения с фактически применённой policy/configuration использовать opaque identity/fingerprint от caller. Несовместимый metadata/mapping contract различать типизированно. Не вводить в core универсальный реестр конфигураций; числовые обозначения релизов в ТЗ не требуются.

## 4. GRD-003 — adapters и boundary conformance

### 4.1. Входы, выходы и canonical arguments

Вход adapter: pipeline, scope factory на invocation, host bind/decode/encode functions, final schema checker, channel policy, mapping configuration identity и host retry policy. Выход: существующие GuardedArgs/GuardedJSONArgs/GuardedDelivery и Decision/PolicyFailure либо host control/error outcome с сохранённой категорией.

Обязательны два args paths (typed и dynamic JSON), один delivery path и negative fixtures. Состояние — immutable config и request-local decisions. Retry counters и pending approvals в guardy не хранить.

Порядок:

1. Собрать актуальный scope, проверить required facts, выполнить raw validation.
2. Decode/bind, разрешённые mutations и post-bind hooks; явно определить mutating и read-only callbacks.
3. Получить final typed/object value и canonical raw bytes, представляющие одни данные. Исходный Raw — только внутренняя диагностика.
4. После всех мутаций выполнить final input schema/shape validation и обязательные policies, относящиеся к исполняемому значению. ShapeProvider.Shape() не является исполняемой проверкой. Для обязательной границы отсутствие checker — ошибка конфигурации.
5. Только после успеха передать downstream авторитетные sanitized данные. Внешние approval binding и dispatch следуют за проверкой. Повторная сериализация/decode/hooks не должны вернуть исходное unsafe значение или изменить проверенные данные без повторной проверки.

Если sanitizer удалил required field или нарушил enum, результат — schema failure и ноль handler calls. Различать incompatible mapping, invalid sanitized payload, missing scope и validator fault; не возвращать успешный noop.

### 4.2. Routing, scopes и resume

Terminal deny не вызывает handler и не превращается в correction; system fault не pass. Использовать Decision.Route с host budget. Зафиксировать bounded retry policy и смысл нулевого бюджета, исключить бесконечный correction loop.

После внешней approval caller повторно предоставляет args и актуальный scope/policy identity; обязательная проверка завершается до handler. Изменившиеся args или policy не используют старый verdict. Guardy возвращает decision/configuration identity; не выдаёт approval и не реализует binding разрешения. Не подменять scopes arguments/delivery scope-ом authorization.

Mapping сохраняет deny/retry/system fault и PolicyFailure через errors.As. Публичный error text отделён от diagnostics и correction feedback. Technical control payload не смешивается с внешним текстом.

### 4.3. Consumers и fallback

Каждое назначение проверяется отдельно: model/context consumption, persistence, export, external delivery. Deny для одного не означает allow или deny для остальных. Consumer получает разрешённую проекцию через DeliverableValue или его замену после clear break; не сериализует целый wrapper с Raw, Reports и внутренним Value.

Callback replacement и fallback проходят обязательные проверки downstream channel. Классификация kind недостаточна для content policy. Fallback проверять отдельным конечным путём без рекурсивного fallback; mandatory check fault не превращать в успех. Если разрешённого fallback нет — suppression/error. Guardy не определяет, какие данные обязательно хранить, и не гарантирует защиту при обходе adapter caller-ом.

### 4.4. Conformance profile и semantic checks

Profile перечисляет реально настроенные границы: input, arguments, handler result, model/context consumption, persistence/export, external delivery. Caller определяет mandatory boundaries. Hosted/remote backend требует adapter либо явного отсутствия покрытия; unsupported mandatory boundary отклоняется при сборке.

Pre-handler check завершается до dispatch. Shadow или параллельная наблюдательная проверка не заменяет enforcement. Post-handler deny не отменяет уже совершённый side effect.

Поставить reusable fixtures для optional integrations; core-тесты используют локальные producers, consumers, handlers и caller types. Deterministic schema/policy rules проверять отдельно от mock semantic checks. Для semantic adapter фиксировать detector/configuration identity и threshold. Timeout/error дают unknown/system fault; shadow observation не enforcement. Качество, false positives/negatives и устойчивость к indirect injection измеряет внешний eval runner.

Fixtures содержат benign controls и adversarial cases: инструкции во внешнем результате, forged provenance, секрет через chunks, опасный callback fallback.

## 5. GRD-001 — streaming release

### 5.1. Входы, profiles и результаты

Вход processor: chunks, stream identity, typed host scope, channel delivery policy, явный release profile, ограничения памяти/размера/времени и validator capabilities. Producer adapter передаёт stage и успешное завершение через trusted API. Поле final=true во входном payload не является управляющим сигналом. Сырой transport chunk не становится автоматически внешним текстом.

Выход: разрешённые delivery units с монотонным sequence и terminal outcome: canonical decision, reason/category, фактически выданные bytes/units и irreversible cursor. Transport failure отличен от guard decision; учитывать short write/partial write честно. Ноль bytes whole-response гарантирует при failure до разрешённой выдачи; ошибка transport после успешной final validation может оставить уже переданный префикс.

| Profile | Гарантия |
|---|---|
| Whole-response | Buffer до trusted completion, final validation полного значения и channel policy до первого byte. Abort/disconnect, incomplete и failure до release дают ноль bytes |
| Validated units | Выпуск законченных units после checks с объявленным bounded context. Гарантия относится к unit, не к полноте документа |
| Best-effort | Явно выбранная incremental semantics; уже выданные bytes неотзывны. Только для consumer, допускающего раннюю выдачу |

Запретить неявный default/downgrade в best-effort. Final-only validator или неизвестный required context отклоняет strict unit profile до выдачи; whole-response caller выбирает явно. Capabilities — заявление интеграции, не доказательство безопасности произвольного regex/semantic judge. Уже показываемый progress использует отдельно выбранный подходящий профиль.

### 5.2. Stages, splitter, redaction

Объявить supported stages partial/unit/final и bounded lookbehind/lookahead. Partial success не отменяет final validation. Unit profile не рекламирует full-object validity. Streaming validators read-only относительно внешних эффектов либо caller явно обеспечивает идемпотентность повторных checks.

Переиспользовать JSON-aware splitter с исправлением edge cases. Framing, schema validity и policy validity проверяются раздельно. UTF-8, JSON и redaction сохраняют корректность на произвольных transport splits. После length-changing redaction нельзя резать output по старым byte offsets. Incomplete unit, malformed JSON и повреждённый UTF-8 имеют явный исход в профилях, обещающих соответствующую корректность.

MVP: whole-response, один bounded-unit splitter, явно обозначенный best-effort path, bounded memory и adversarial split suite.

### 5.3. State, errors, telemetry

Один processor владеет pending buffer, decoder/splitter state, validation state и irreversible release cursor. Зафиксировать receiving/validating/released/terminal transitions; abort не flush. Повторный terminal call не повторяет выдачу; Write после terminal не возобновляет stream. Документировать concurrency contract.

Ограничивать память до копирования неограниченного входного chunk. Учитывать pending/overlap и redacted output. Buffer/unit/input limit и timeout завершают поток без аварийного flush. Один большой завершённый JSON или бесконечный whitespace prefix не обходит лимит. Передавать context/cancellation в проверки; пользовательский validator, игнорирующий context, нельзя объявлять принудительно остановленным.

Типизированные категории: incomplete unit/input, buffer/size limit, validation timeout, validator fault, unsupported release profile, blocked delivery, downstream delivery failure. Guard-категории сохраняют Decision/PolicyFailure. Mandatory validator fault/unavailability не снижают профиль.

Fallback выпускается по отдельному проверяемому правилу и имеет собственный delivery outcome; он не продолжает заблокированный ответ незаметно. Observer получает stream identity, stages, counters и safe metadata; raw payload — opt-in. Sampling/отключение observer не меняет decisions или bytes.

Исправить прежнее обещание, что fixed overlap предотвращает любой boundary bypass. Миграцию начинать с каналов, где ранняя выдача неприемлема; измерить latency, peak pending memory и check count при разных splits. Сериализация состояния, distributed replay, отзыв уже показанных данных и собственный transport вне scope.

## 6. GRD-002 — optional scoped recipe

Использовать PolicyValidator[T], ScopeKey[T] и ExecutionScope. Caller сохраняет собственные типы; общая обязательная мегаструктура metadata не нужна. Новый core primitive вводить только при доказанной невозможности композиции существующих контрактов.

Вход: BYOT value, scoped facts, policy/configuration identity. Facts: необходимые origin references, claimed и host-confirmed trust, classification, audience/destination, transformation identity и metadata contract identity. Required facts объявляет policy. Projection adapter находится вне core, переносит references, не создаёт provenance storage.

Выход: canonical decision/failure, sanitized value и ограниченные evidence references. Состояние request-local. Различать missing policy fact, incompatible metadata contract, validator fault и policy rejection; unknown source не считается безопасным.

Инварианты:

- Claims из payload не записываются в host-confirmed facts: trusted=true в тексте не повышает доверие.
- Summarization/redaction/transformation не повышают trust и не стирают references автоматически; declassification задаётся явным host rule.
- Content validation не меняет ACL/capabilities и не разрешает внешнее действие.
- Findings, safe messages и evidence references не содержат raw secrets; forensic storage обеспечивает приложение.
- No-provenance policy profile допустим как явно выбранный ограниченный режим, не как fallback обязательной проверки.

MVP: недоверенный документ → преобразованный context/value → arguments, плюс один output destination с redaction. References сохраняются на всём пути. Миграция начинается с инвентаризации sources/channels и required facts выбранной границы. Обучение detector, автоматическая бизнес-классификация и глобальный policy language вне scope.

## 7. Подтверждённые P1-дефекты: отдельный subagent-аудит

Все четыре сценария воспроизведены через публичный API на текущем коде. Это блокирующие дефекты для заявления новых safety guarantees, не утверждение о P0. Отсутствие новых profiles само по себе не объявляется багом. Воспроизведения ниже самодостаточны для будущих regression tests.

### BUG-01 — stream выдаёт данные при system fault

Место: stream.go:387–393, GuardWriter.validateAndWrite. Проверяются только retryable correction и terminal deny, но не system fault.

Arrange: fast validator возвращает исходный SECRET, Report{Action: ActionBlock, Disposition: DispositionSystemFault}, nil error. Act: NewGuardWriter, Write(SECRET), Close. Факт: обе операции успешны, consumer получает SECRET.

Исправление: единая canonical decision gate для всех неразрешённых исходов. Fault должен стать sticky terminal error; не ограничиваться проверкой ActionBlock.

Acceptance: ноль bytes для этого сценария, PolicyFailure содержит system fault, повторные Write/Close не выдают данные. Проверить fast/policy/slow paths, report-only faults и validator errors.

### BUG-02 — pointer BYOT обходит post-bind validation

Место: args.go:133 и decode.go:15–20. В invokePostBind передаётся &value; для T=*Input это **Input, не реализующий метод (*Input).ValidatePostBind.

Arrange: Input{Amount int}, pointer-receiver ValidatePostBind запрещает Amount < 0. Act: одинаковый JSON {"amount":-1} через CompileArgs[Input] и CompileArgs[*Input]. Факт: value-path возвращает retry, pointer-path — invalid Value и nil error.

Исправление: определить поддерживаемые value/pointer формы и вызвать domain validation для фактического значения ровно один раз. Не требовать от caller менять тип ради обхода дефекта.

Acceptance: одинаковые нарушения дают одинаковый отказ для value и pointer T, handler не вызывается. Положительные controls проходят. JSON null/nil pointer имеют явно заданное безопасное поведение без panic и скрытого bypass.

### BUG-03 — overlap раскрывает PII и повреждает replacement

Место: stream.go:166–175, stream.go:392–402. Overlap хранит уже выданные bytes; после redaction output режется по прежней длине overlap.

Arrange: Pipeline с ext.NewPIIValidator(), writer с WithMaxChunkSize(5). Act: Write("alice@ex"), Write("ample.com"), Close. Факт: consumer получает "aliceCTED]" без ошибок: исходный префикс уже выдан, replacement обрезан.

Исправление: strict release удерживает непроверенный pending fragment, а offsets привязаны к корректному представлению после transformation. Best-effort честно документирует допустимую раннюю выдачу, но не оправдывает повреждение replacement.

Acceptance: whole-response для всех splits исходной строки даёт целый одобренный replacement без исходного префикса, потерь/дубликатов и нарушения UTF-8. Для bounded units повторить с rule, явно объявляющим подходящий bounded context; несовместимый PII rule отклонить при сборке. Проверить сокращающие и расширяющие replacements. Не обещать arbitrary-length email detection для fixed overlap.

### BUG-04 — aggregation теряет terminal disposition и допускает execution

Место: guardy.go:108–144 (RunResult.Decision), pipeline.go:226–234, interceptor.go:32–37. Pipeline останавливается по disposition, но агрегатор выбирает report по Action.

Arrange: первый fast validator возвращает ActionRedact; второй — ActionPass, Fatal:true. Act: WrapInput над этим pipeline. Факт: выбирается redact report, next вызывается, error=nil. При этом DeriveDisposition явно определяет fatal pass как terminal deny.

Исправление: единая агрегация effective disposition с документированным приоритетом и согласованным canonical Decision. Нельзя чинить только WrapInput; все границы должны видеть один итог.

Acceptance: deny/system fault никогда не уступают pass/redact, результаты безопасны при перестановках reports и nondeterministic slow-path order. Проверить fatal pass/redact/retry, явные dispositions, shadow и validator errors. WrapInput не вызывает handler; Args/Delivery/Route/stream согласованы. При сочетании deny и fault выбранный приоритет документирован, ни один исход не становится allow.

### Границы аудита

Прочитаны core pipeline, decision/disposition/routing, typed/dynamic args, stream, delivery и PII. Субагент выполнил go test ./... и go test -race ./...: оба прошли; существующие тесты не покрывают четыре воспроизведения. Nested modules и live providers не проверены этим запуском. Другие наблюдения §2 — требования/риски контракта, не дополнительные подтверждённые критические дефекты.

## 8. Acceptance criteria: Arrange–Act–Assert

Каждая строка — отдельный проверяемый сценарий. Регрессии BUG-01–04 обязательны дополнительно.

| ID | Arrange / Act | Assert |
|---|---|---|
| C01 | Redact PII; typed и dynamic adapter | Handler получает согласованные sanitized value/object и canonical bytes |
| C02 | Mutation удаляет required field или нарушает enum после ранней schema check | Final schema failure, handler calls = 0 |
| C03 | Deny/correction/exhausted budget/fault через mapping и route | Категории и errors.As сохранены; deny/fault не dispatch, бесконечного retry нет |
| C04 | Scope/policy/args изменились во время approval; resume | Fresh scope и проверка до handler, старый verdict не используется |
| C05 | Technical payload и callback replacement/fallback | Разрешённый fallback или suppression, content policy не обойдена |
| C06 | Один результат и разные model/storage/export policies | Проверки независимы; serialized forbidden channel без исходных value/raw/reports |
| C07 | Remote backend без mandatory capability; собрать profile | Construction error до выполнения, coverage не выдумано |
| C08 | Pre-handler deny и отдельно shadow observation | Deny исключает side effect, shadow не enforcement |
| C09 | Observer включён/отключён/sampled | Decisions, handler calls и released bytes совпадают |
| C10 | Mock semantic error/timeout/shadow block/benign pass | Fault, observation и pass различимы; false pass не синтезирован |
| S01 | Секрет на каждом byte split короткого fixture, включая UTF-8 | Strict delivery не содержит запрещённых bytes; rule/profile совместимы |
| S02 | Final-only правило с bounded-unit profile | Ошибка сборки до выдачи |
| S03 | Whole-response, abort/disconnect до completion | Ноль bytes, incomplete outcome |
| S04 | Partial JSON без required field; trusted final | Final failure, whole-response ничего не выдаёт; unit не заявляет full-object validity |
| S05 | Payload содержит final=true, producer не завершён | Payload не запускает final/release |
| S06 | Большой chunk/законченный JSON/whitespace prefix/расширение redaction и лимиты | Bounded memory, typed terminal error, без unsafe flush |
| S07 | Timeout/cancellation/report-only system fault mandatory validator | Нет непроверенной выдачи и downgrade, fault сохранён |
| S08 | Units, partial transport write/error, повторный terminal call и поздний Write | Sequence монотонен, bytes фактические; без replay/возобновления |
| S09 | UTF-8/JSON split и length-changing redact | Корректность по profile; framing не заменяет schema validation |
| S10 | Blocked stream и отдельно разрешённый/запрещённый fallback | Отдельный проверенный outcome, нет смешения или unsafe fallback |
| S11 | Large benign input при разных splits; измерить allocations/latency/check count | Pending не превышает лимит, tradeoffs profiles документированы |
| P01 | Untrusted source → transformation → arguments | Сохранены source/trust linkage и bounded evidence |
| P02 | Forged trust claim | Host-confirmed facts неизменны |
| P03 | Нет required source/destination либо несовместима metadata | Различимый fail closed, не safe unknown |
| P04 | Destination допускает redaction | Только sanitized projection; внешняя authorization всё ещё обязательна |
| P05 | Host declassification/no-provenance profile | Только явный выбор, findings/telemetry без raw secrets |
| I01 | API payload, batch transform и fake producer/consumer | Core работает без runtime/provider/UI/recorder и обязательных integration dependencies |

## 9. Проверка полноты и поставка

| Требования issue | Покрытие |
|---|---|
| GRD-001: profiles, capabilities, stages, completion, units, state/errors, fallback/telemetry, MVP/migration | §5; S01–S11, C09; BUG-01/03 |
| GRD-002: BYOT facts, source/trust, canonical result/errors, declassification/privacy, recipe/MVP | §6; P01–P05 |
| GRD-003: typed/dynamic adapters, canonical schema after mutations, routing/scopes и ownership | §4.1–4.2; C01–C04; BUG-02/04 |
| Consumers, serialized projections, callback/fallback и channel policy | §4.3; C05–C06 |
| Mandatory coverage, remote paths, pre-handler ordering, resume, semantic/shadow, adversarial/benign fixtures | §4.4; C04–C10 |
| Независимость, отсутствие дублирования, внешняя authorization/storage/evaluation, unsupported multimodal | §1–2; I01 |
| Порядок MVP, решения до реализации, evidence/limitations, release/closeout | §2–3, §7, §9–10 |

Evidence review issue обосновывает требования; внешние SDK и их API в поставку не копировать. Наличие fixtures не доказывает качество semantic detector, полноту защиты системы или успешную работу с live providers. Прежние закрытые аудиты не переоткрывать автоматически.

Поставка: обновлённые contracts/implementation, reusable conformance suite, optional adapters/reference recipes, AAA regression tests, Godoc, README и мигрированные examples. make test и make lint обязательны; Makefile запускает race tests по модулям. Проверить зависимости core и самостоятельное использование. На этапе подготовки ТЗ код и release не менять.

## 10. Release guidance и closeout

Полный объём — make release-break: clear break обязателен, совместимость не критерий приёмки. make release-patch применим только к отдельно выделенному несущественному исправлению без изменения публичного контракта/поведения; такой patch не закрывает task17 целиком.

После реализации, успешной приёмки и публикации результата закрыть исходную issue. Сопоставить GRD-001/002/003 и BUG-01–04 с реализацией и тестами. Отложенный/отклонённый пункт требует явного мотивированного решения и видимого статуса; не засчитывать его как реализованный. При декомпозиции добавить ссылки на дочерние issues. Одного наличия ТЗ недостаточно для закрытия.

Авторам issue явно сообщить в closing comment:

- Удалённые/заменённые APIs и рабочие примеры до/после миграции.
- Выбор stream profile, bounds, trusted completion и capabilities/stages; обработку terminal outcome и partial delivery.
- Fresh scope/facts и policy identity при invocation/resume.
- Final schema/policy checks и использование только authoritative sanitized args/canonical bytes.
- Раздельные policies для model/context, persistence/export и external delivery; проверку fallback и безопасную проекцию.
- PolicyFailure через errors.As, Decision.Route и host retry budget; data decision не выдаёт approval.
- Исправленные дефекты, затронутые сценарии прежнего кода и обязательные действия callers.

Приложить ссылку на task17, реализацию, результаты проверок и опубликованный release. В migration text не использовать названия других библиотек и числовые обозначения релизов.
~~~~~~
