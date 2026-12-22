---
id: 0025
title: "Унифицировать телеметрию и диагностику потока"
status: done
priority: medium
created: 2026-10-05
---

## Зачем

Чтобы наблюдатель различал исходы без раскрытия содержимого запроса.

## Что сделать

Унифицировать телеметрию и диагностику потока. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [c4ed1f7](https://github.com/skosovsky/guardy/commit/c4ed1f7c73398e73cc3ca4fd7684ffa0e17e05bc).

## Заметки

Архив. Источник — `.cursor/task/task25.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 25: canonical telemetry и точная диагностика streaming

Статус: DONE. Приоритет: P2. База: `7e20839`.
Общие соглашения: [README](README.md). Итоговые категории сверить после task23–24.

## Цель

Наблюдатель должен отличать успешную проверку, policy denial, correction и fault,
не восстанавливая решение по Action или тексту ошибки. Стандартный OTel middleware
должен работать с поддерживаемыми streaming profiles без ручного capability wrapper.
Диагностика framing должна различать неверные данные и исчерпание лимита.

## Основания в текущем коде

- `ext/guardyotel/middleware.go:recorder.validate/reportAttrs` определяет ошибку и span
  status только по Go error; экспортирует Action, но не canonical Disposition.
  Report `{Action: ActionPass, Disposition: DispositionSystemFault}` с nil error
  приводит к system fault pipeline, но OTel показывает pass/error=false/status OK.
- `DecisionFromReport` уже нормализует reports и shadow. Не дублировать таблицу
  приоритетов/валидности report в OTel, не менять returned report ради telemetry.
- `guardyotel.NewMiddleware` возвращает bare ValidatorFunc. `release.go` правильно
  проверяет capabilities каждого слоя и отклоняет его для unit/best-effort.
  Whole-response работает. Это отсутствующая декларация wrapper, не bypass core.
- `release.go:nextJSONUnit` переводит любую ошибку frameScanner.json в StreamLimit.
  Но `stream_splitter.go` возвращает также «JSON unit must be object or array»
  на scalar/неверный начальный символ, даже когда байтовый бюджет не исчерпан.
- `semantic.go` сохраняет Score при block, но теряет при pass. Это мешает оценке
  threshold через reports; real detector benchmark библиотека не предоставляет.
- `observer.go` уведомляет только о shadow blocks; OTel измеряет вызовы validators.
  Ни один из них не является полным audit ledger выполнения и передачи данных.

## Конечный контракт и реализация

1. Зафиксировать telemetry projection вызова validator: canonical disposition,
   policy outcome и execution fault. Action допустим как дополнительная диагностика,
   но не как итог. Ошибка Go и invalid/explicit fault report не выглядят как pass.
   Policy deny/correction различимы и не обязаны означать инфраструктурный span error.
2. Использовать shared core decision semantics. Для shadow различать наблюдаемое
   нарушение и применённое решение; необязательный shadow block не превращать в
   enforcement deny, fatal/invalid report/fault не скрывать shadow-флагом.
   Отдельно описать предел: middleware видит вызов правила, а не финальную доставку
   и не все ошибки orchestration после своего возврата.
3. Сохранить приватность: bounded enum dimensions; metadata allowlists; никаких
   произвольных error messages, Report/Scope/feedback, raw payload или score в labels.
   Existing payload capture остаётся только явным opt-in. Span status text статичен.
4. Дать встроенному OTel wrapper точную декларацию собственных stream capabilities.
   Не ослаблять проверку delegate и внутренних middleware. Unit/partial допускаются
   только если вся цепочка и базовое правило их поддерживают; OTel не повышает
   final-only/unknown rule до unit-safe. Обновить executable OTel streaming example.
5. Типизировать причины framing в достаточной мере, чтобы отличать malformed или
   несовместимый JSON unit, incomplete input и превышение лимита. Не парсить строки
   ошибок. Обновить canonical terminal outcome/observer projection согласованно,
   сохранив actual released bytes и sticky terminal state.
6. Сохранять конечный semantic score и на pass, без изменения шкалы/threshold и без
   утверждения, что score — вероятность. Не добавлять provider client, eval runner
   либо автоматический экспорт score. Документировать использование caller reports
   для внешней калибровки; existing evaluation protocol не переписывать с нуля.

## Приёмка

- Exporter-level AAA tests: pass, redact, deny, correction, explicit fault с nil error,
  error без report, invalid enum/non-finite report, shadow block и fatal shadow.
  Сопоставить экспорт с core decision; raw ActionPass не скрывает system fault.
- Privacy regression tests через реальный in-memory exporter: secrets в error,
  reason, feedback, payload и непрошедших allowlist labels отсутствуют по умолчанию.
  Telemetry не меняет возвращённые данные, report, ошибку или решение pipeline.
- Whole/unit/best-effort с OTel: допустимые цепочки компилируются; unknown/final-only
  inner rule и несовместимый вложенный middleware по-прежнему отклоняются.
  Проверяются реальные consumer bytes, а не только CompileStream return.
- JSON matrix: scalar, invalid first byte, malformed object, незавершённый объект,
  exact limit и превышение limits; категории устойчивы к transport partitioning.
  Отказ до первой разрешённой unit не выдаёт bytes; ранее выданный prefix учитывается.
- Сохранены stream operation bounds, bounded memory, UTF-8, redaction expansion,
  fallback, short writes и trusted Complete. Не перепроектировать ring buffer/scanner.
- Semantic pass/block сохраняют полученный конечный score; NaN/Inf остаются fault.
- `make test`, `make lint` во всех модулях; docs не называют telemetry authorization
  audit и не заявляют статистическую эффективность synthetic/mock tests.

## Вне задачи

Полный decision ledger, traces агентной траектории, lineage/provenance storage,
автоматическое определение безопасных metadata, блокировка зависшего io.Writer,
cross-unit semantic detection и платные/сетевые benchmark runs.

## Результат

Canonical per-call OTel projection/shadow/fault без secret labels, собственные wrapper capabilities без upgrade delegates, типизированный JSON framing с устойчивой категорией на budget boundary, конечный semantic score на pass/block. Полнота 100% (16/16), подтверждённых незакрытых ошибок нет, test/lint PASS все18 модулей. Независимые отчёты и логи в reports/task25-*.

Коммит: `c4ed1f7 fix: telemetry` (подписан).
~~~~~~
