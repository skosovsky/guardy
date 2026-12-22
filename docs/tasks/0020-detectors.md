---
id: 0020
title: "Исправить встроенные валидаторы и описать пределы детекторов"
status: done
priority: medium
created: 2026-10-04
---

## Зачем

Чтобы явно ограничить область действия встроенных детекторов.

## Что сделать

Исправить встроенные валидаторы и описать пределы детекторов. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [4d45d38](https://github.com/skosovsky/guardy/commit/4d45d38b0d72de1c98730d7b08b7884fab72d90c).

## Заметки

Архив. Источник — `.cursor/task/task20.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 20: корректные стандартные валидаторы и явные ограничения детекторов

Статус: DONE. Приоритет: P2. Зависимость: task18 для reports/control semantics.
Общие соглашения: [README](README.md).

## Цель

Исправить конкретные дефекты `ext`, согласовать detector adapters с управлением
выполнением и убрать обещания защиты, которые текущие алгоритмы не обеспечивают.
Результат остаётся набором универсальных компонентов, без встроенного AI-провайдера
или попытки создать полный DLP/prompt-injection продукт.

## Основания в коде

- `ext/wordlist.go`: `\b[\p{L}\p{N}_]+\b` и replacement pattern с `\b`.
  В Go граница ASCII-only: blocklist `секрет,secret` пропускает `секрет` и `ok секрет`.
- `ext/pii_masking.go`: email → phone → card заменяются последовательно по уже
  изменённому тексту. Воспроизведено: `4111111111111111` → `[REDACTED]111111`.
  `+7 (999) 123-45-67` и `4111 1111 1111 1111` не распознаются.
- `ext/ml_validator.go`: `Classify(string)` не получает context, Validate его игнорирует.
  Это адаптер classifier, а не поставляемая модель; score не имеет такого же явного
  finite-value контракта, как `semantic.go`.
- `ext/tag_sanitizer.go` ищет ограниченный набор XML-like system tags;
  `ext/output_classifier.go` использует эвристику JSON/tool keys. Они не устанавливают trust.
- `build/compile.go`: sensitivity preset меняет состав rules и длину; это не измеренная
  надёжность. `ext/token_vault.go` восстанавливает известные токены без проверки получателя.

## Контракт и реализация

1. Определить Unicode token semantics для blocklist/allowlist/redact одинаково:
   буквы, числа, underscore, combining marks, пунктуация и case handling. Не менять
   конфиденциальный текст посредством неявной Unicode normalization. Если выбран режим
   normalization, он должен быть явно указан и проверяться одинаково при match/replacement.
2. Исправить overlap PII detections: сначала найти spans на исходном тексте, затем
   разрешить пересечения и выполнить replacements без утечки хвостов и повторного
   распознавания сгенерированных replacements/tokens. Иной алгоритм допустим при тех же инвариантах.
3. Определить конечный набор поддерживаемых PII formats и покрыть его положительными
   и отрицательными примерами. Решить явно, какие международные телефоны/форматы карт
   поддерживаются; unsupported formats перечислить как ограничения. Не обещать global PII coverage.
4. Сделать detector adapter context-aware с clear break вместо второго старого
   `Classify` интерфейса. Контракт cancellation кооперативный; не скрывать зависание
   бесконечной goroutine. Для score определить допустимые значения; NaN/Inf не success.
   Сохранить BYOT/custom validators и отсутствие model SDK в core/ext.
5. `build` должен собирать явно объяснимые правила. Удалить либо переименовать preset,
   если его название подразумевает неподтверждённую security strictness; не сохранять
   старый alias ради совместимости. Не превращать builder в policy generator.
6. Отделить tool-like JSON heuristic от доверенного `PayloadKind`, выставленного
   host adapter. Tag matcher описывать как matcher, а не WAF/универсальный injection guard.
7. Для reversible redaction явно закрепить: токен не является правом на раскрытие;
   lifecycle vault и разрешение получателя принадлежат host. В примере показать host
   decision до восстановления и отдельную проверку конечной выдачи. Не добавлять ACL в TokenVault.

## Приёмка

- Кириллица и смешанные алфавиты корректно работают в blocklist, allowlist и redact;
  detection и replacement согласованы, нет исхода redact без ожидаемого изменения.
- Полный распознанный PII span удаляется; вложенные/пересекающиеся совпадения и token
  replacements не оставляют частей, которые контракт обещает скрыть.
- Benign controls покрывают обычные числа, пунктуацию и Unicode text; не тестировать
  качество только на вредоносных примерах. Проверяется literal replacement с `$` и `\`.
- Classifier получает caller context; error, cancellation и invalid score дают fault
  по task18. Нет late delivery после отмены и неконтролируемых background workers.
- `build` tests фиксируют фактический состав каждой конфигурации, а не оценку её безопасности.
- README, Godoc, `examples/input_guard`, `custom_validator`, `multi_turn`,
  `output_guard`, `reversible_redaction` описывают реальные возможности.
  `MapSlice` не позиционируется как анализ межсообщенческого контекста.
- Тесты targeted + все nested modules проходят; ненужный legacy удалён.

## Вне задачи

Обучение детекторов, расширение до универсального DLP, управление секретами,
автоматическая классификация provenance, полноценный Unicode spoofing detector и
универсальная блокировка инструкций на естественном языке.

## Приёмка

Полнота: 14/14 = 100% (`/root/task20_completeness`). Корректность: незакрытых подтверждённых дефектов нет (`/root/task20_correctness`). Оба ревью проведены независимо на конечном коде после исправлений. Targeted tests, `make test` и `make lint` прошли во всех 18 модулях, exit 0. Отчёты: `reports/task20-completeness.md`, `reports/task20-correctness.md`.

Коммит: `4d45d38 fix: validators`.
~~~~~~
