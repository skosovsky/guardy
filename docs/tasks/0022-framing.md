---
id: 0022
title: "Обрабатывать поток по частям под нагрузкой"
status: done
priority: medium
created: 2026-10-04
---

## Зачем

Чтобы разбиение потока не меняло результат и не требовало неограниченной памяти.

## Что сделать

Обрабатывать поток по частям под нагрузкой. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [7e20839](https://github.com/skosovsky/guardy/commit/7e208397f81d76dbb565f3ad5776e3ca4f1a0f57).

## Заметки

Архив. Источник — `.cursor/task/task22.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 22: инкрементальное streaming framing и приёмка под неблагоприятной нагрузкой

Статус: DONE. Приоритет: P2. Общие соглашения: [README](README.md).
Можно реализовывать независимо от task19–21; итоговые fault tests сверить с task18.

## Цель

Устранить повторную обработку накопленного потока, проверить стоимость framing и
буферизации на больших units и мелких transport writes. Сохранить существующие
гарантии release и ограничений памяти. Это задача runtime robustness, не новый
stateful semantic detector и не анализ истории агента.

## Основания в коде

- `stream.go:jsonValueBoundary` заново начинает разбор накопленного JSON;
  `stream_splitter.go:nextJSONUnit` вызывает его на pending buffer.
- `release.go:nextJSONUnit` повторяет scanning после очередной записи, включая
  ожидание trailing whitespace/следующего значения; `newlineUnitBoundary` тоже
  сканирует pending с начала. Для длинного unit по одному байту это квадратичная
  работа framing. Это вывод по алгоритму, не измеренный в аудите latency/DoS exploit.
- `releasePending` копирует хвост pending после каждого unit: проверить отдельно
  стоимость большого transport chunk со множеством коротких units.
- `release_benchmark_test.go` и `STREAM_MEASUREMENTS.md` измеряют короткие benign
  newline units. Они не подтверждают асимптотику большого JSON или незавершённой строки.
- Текущий контракт уже включает trusted Complete, sticky terminal state, byte budgets,
  middleware capabilities, cancellation после validator и фактические released bytes.
  Эти механизмы не нужно проектировать заново.

## Контракт и реализация

1. Сначала добавить воспроизводимые adversarial benchmarks и зафиксировать baseline.
   Разделить стоимость framing/buffer management, validation, scope и writer.
2. Ввести request-local incremental scanner state для JSON/newline: позиция,
   string/escape/nesting и ожидаемый конец unit. Уже обработанный prefix не сканируется
   снова при каждом Write. После release/reset/terminal состояние согласовано с буфером.
3. Устранить повторное копирование больших хвостов на каждом маленьком unit, если
   baseline подтверждает проблему. Добиться амортизированной линейной работы framing
   и buffer management относительно bytes плюс числа units; callbacks сюда не входят.
4. Сохранить транспортно-независимое включение trailing framing whitespace в JSON unit,
   удержание последнего значения до следующего или Complete, UTF-8 и синтаксическую
   проверку JSON до/после transformations. Framing не заменяет schema/policy checks.
5. Не ослаблять MaxInput/Unit/Pending/OutputBytes, включая расширение redaction;
   ограничения учитывают retained buffer/state, а не только длину видимого slice.
   Никаких безлимитных очередей или скрытых goroutines для обхода timeout.
6. Сохранить profiles: whole-response не выдаёт до проверки целого; unit rules только
   unit-local; best-effort не получает обещаний whole-value safety. Неподдерживаемые
   capabilities отклоняются при compile, включая middleware layers.

## Приёмка

- Benchmarks: длинная newline unit без delimiter до конца; большой JSON со strings,
  escapes и nesting; незавершённый JSON; длинный trailing whitespace; много коротких
  units в одном Write. Матрица размеров и split=1/small/full.
- Нефлейковая проверка стоимости scanner/buffer work через внутреннюю test instrumentation
  или эквивалентный счётчик операций: рост линейный/амортизированно линейный в заявленной
  зоне. Не вводить публичный profiling API и не делать CI зависимым от wall-clock threshold.
- Partition tests проверяют одинаковые решения, порядок units, байты и предельные
  ошибки при разных разбиениях одного входа, в том числе UTF-8 и escape sequences.
- Сохраняются edge cases ровно на MaxUnitBytes, unit + trailing whitespace,
  MaxPendingBytes > MaxUnitBytes для JSON framing и redaction expansion.
- Abort/Close/Complete, validator faults, cancellation, partial/short transport writes,
  fallback и writes-after-terminal проходят существующую и расширенную regression suite.
- Scope/validator/writer остаются caller-owned и кооперативными по cancellation;
  документация не обещает принудительно остановить зависший callback.
- Обновлён `STREAM_MEASUREMENTS.md`: команды, окружение, before/after, allocation и
  pending-memory наблюдения. Числа не выдаются за гарантию latency live detector.
- Заменённые stateless scanning paths удалены, если больше не нужны; нет legacy profile.

## Вне задачи

Cross-unit semantic lookaround, agent trajectory analysis, network deadlines хоста,
stream retry/replay после частичной доставки и изменение выбранного caller release profile.

## Приёмка

Полнота 15/15 = 100% (`/root/task22_completeness`); корректность принята без подтверждённых незакрытых дефектов (`/root/task22_correctness`). Обе независимые проверки повторены на конечном коде, включая many-json operation matrix и исправленные measurement descriptions. Targeted tests, полный `make test` и `make lint` прошли во всех 18 модулях, terminal exit 0. Отчёты: `reports/task22-completeness.md`, `reports/task22-correctness.md`. Before/after logs и baseline benchmark сохранены в `reports/task22-*`; измерения не являются гарантией latency callbacks.

Коммит: `7e20839 perf: streaming`.
~~~~~~
