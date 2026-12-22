---
id: 0023
title: "Согласовать обработку ошибок обратных вызовов"
status: done
priority: medium
created: 2026-10-05
---

## Зачем

Чтобы потребитель мог отличить отмену от ошибки правила.

## Что сделать

Согласовать обработку ошибок обратных вызовов. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [79197fd](https://github.com/skosovsky/guardy/commit/79197fda2230a1d1e572a17915b36d2f7fcfe962).

## Заметки

Архив. Источник — `.cursor/task/task23.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 23: единый контракт ошибок выполнения на границах callbacks

Статус: DONE. Приоритет: P2. База: `7e20839`.
Общие соглашения: [README](README.md). Согласовать equality с task24;
task25 использует конечные категории ошибок этой задачи.

## Цель

Отделить отмену/сбой выполнения от исправимого нарушения данных и устранить panic
во встроенной equality policy. Один и тот же результат должен корректно читаться
через Decision, PolicyFailure и errors.Is независимо от typed/dynamic adapter.
Это контракт универсальной библиотеки валидации; управление retries остаётся у хоста.

## Основания в текущем коде

- `args.go:ArgsPipeline.Validate` немедленно переводит ошибку `invokePostBind`
  в ActionRetry; `ctx.Err()` проверяется только после canonical/final checking.
  Hook, отменяющий context и возвращающий `context.Canceled`, даёт correction,
  `errors.Is(err, ErrRetryRequested) == true` и теряет cancellation cause.
- `json_args.go:JSONArgsPipeline.Validate` возвращает отказ schema callback до
  проверки context. Callback с cancel + retry report воспроизводит ту же проблему.
- Caller codec в `args.go` тоже имеет ранние error paths. Проверить границы decode,
  post-bind, encode и schema, а не исправлять только два найденных return.
- `policy.go:typedAttributeEqualsValidator.Validate` использует `got != v.want`.
  `ScopeKey[any]` и `any([]string{"allowed"})` допустимы для generic constraint,
  но сравнение паникует. Deprecated `NewAttributeEquals` имеет ту же проблему.
- `pipeline.go` перехватывает panic только в slow goroutines. Это не повод
  маскировать ошибку встроенного comparator общим recover вокруг всего pipeline.
- `semantic.go:SemanticValidator.Validate` и `llm_judge.go:LLMJudge.Validate`
  делегируют callback без проверок context до/после. Через Pipeline поздний успех
  уже блокируется, прямой публичный вызов Validate такой гарантии не имеет.
  `ext/ml_validator.go` содержит образец кооперативного контроля callback.

## Конечный контракт и реализация

1. Сначала зафиксировать в Godoc/CONTRACTS и regression tests приоритет cancellation
   на callback boundary. Проверять context до callback и непосредственно после его
   возврата, до интерпретации отчёта как pass/deny/correction и до следующего этапа.
   Ошибки, оборачивающие Canceled/DeadlineExceeded, тоже не считать ошибками данных.
2. На публичных args boundaries возвращать canonical system fault с сохранённой
   причиной для errors.Is; Decision объекта и PolicyFailure согласованы. Обычная
   ошибка domain post-bind при живом context остаётся correction. Не превращать
   все ошибки данных в infrastructure fault и не выдавать raw causes пользователю.
3. Распространить кооперативный контракт на direct semantic/judge Validate: отменённый
   context не запускает callback; поздний результат после отмены не становится pass.
   Pipeline по-прежнему нормализует ошибки адаптеров. Никаких фоновых goroutines,
   принудительного завершения callback или обещаний остановить его side effects.
4. Equality policy сохраняет семантику Go equality для фактически сравнимых значений.
   Динамически несравнимые значения дают диагностируемый configuration/scope fault,
   а не panic, pass или обычный mismatch. Проверять interface values и структуры,
   содержащие interface fields. Не подменять `==` неявным DeepEqual. Для caller-defined
   сравнения использовать существующую custom policy возможность; новый comparator
   API вводить только при необходимости, без reflection-based domain semantics.
5. Удалить заменённые deprecated equality entry points, обновить всех repository
   consumers. Clear break: без aliases, V2, compatibility flag и двух реализаций
   одной проверки. Точечные helpers допустимы, новый callback runtime не нужен.

## Приёмка

- AAA regression matrix: typed value/pointer args, dynamic schema, caller codec;
  context отменён заранее, отменён внутри callback, истёк deadline; callback вернул
  success, domain error или correction report. Для релевантных комбинаций проверять
  system fault, errors.As PolicyFailure, errors.Is cause и отсутствие retry routing.
- После cancellation не вызываются следующие callbacks, handler и consumer.
  Проверять реальные счётчики вызовов, а не только значение Report.
- Benign post-bind correction при живом context сохраняется; успешная mutation
  проходит canonical encoding и финальную проверку ровно один раз.
- Equality: string/int, interface со сравнимым значением, []string/map внутри any,
  struct с несравнимым interface field, missing/type-mismatched fact. Нет panic;
  обычный mismatch остаётся deny, неисполнимая проверка — fault.
- Direct и Pipeline semantic/judge scenarios проверяют pre/post cancellation;
  existing slow sibling cancellation, shadow и fault priority не регрессируют.
- Воспроизведения находятся в repository tests, не зависят от `/tmp` файлов аудита.
- Targeted tests, затем `make test` и `make lint` для всех nested modules;
  документация и примеры соответствуют единственному конечному API.

## Вне задачи

Планировщик retries, atomic authorization, rollback пользовательских side effects,
изоляция недоверенного Go-кода, автоматический deep copy произвольного T и общий
panic containment framework. Defect — нарушение fault contract, не доказанный
обход выполнения запрещённого handler.

## Результат приёмки

Полнота: 100% (15/15), отдельный reviewer `/root/task23_completeness`.
Корректность: принята отдельным `/root/task23_correctness`, подтверждённых незакрытых
ошибок в scope нет. Финальная delta вложенной cancellation повторно принята обоими.
Targeted/race regressions, make test и make lint прошли во всех 18 модулях, exit 0.
Отчёты и полные логи: `reports/task23-completeness.md`, `reports/task23-correctness.md`,
`reports/task23-checks.md`, `reports/task23-test.log`, `reports/task23-lint.log`.

Коммит: `79197fd fix: failure contracts`.
~~~~~~
