---
id: 0026
title: "Обеспечить независимость модулей при выпуске"
status: done
priority: medium
created: 2026-10-05
---

## Зачем

Чтобы выпущенные модули собирались за пределами рабочей копии.

## Что сделать

Обеспечить независимость модулей при выпуске. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [e7e1c8c](https://github.com/skosovsky/guardy/commit/e7e1c8c51e656e94106c5cf7c101ef0bc7d139d1).

## Заметки

Архив. Источник — `.cursor/task/task26.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 26: самостоятельность модулей и проверяемая подготовка релиза

Статус: DONE. Приоритет: P2. База: `7e20839`.
Общие соглашения: [README](README.md). Инфраструктуру можно делать отдельно;
финальный release candidate проверять после task23–25. Публикация не входит в задачу.

## Цель

Доказывать работоспособность поставляемого набора модулей, а не только checkout с
go.work и локальными replace. Все внутренние зависимости release candidate должны
ссылаться на согласованные версии. Подготовка и локальная проверка не публикуют теги.

## Основания в текущем коде

- `scripts/release.sh` заменяет только `v0.0.0`; например, `build/go.mod` уже требует
  core и ext/jsonschema `v0.11.1`. После удаления replace новый submodule tag сохранит
  прежние зависимости. Это скрывается workspace-подстановкой текущих исходников.
- Script использует BSD `sed -i ''`, меняет текущий checkout на detached HEAD,
  делает `git add .`, а затем `git push origin --tags`. Ошибка между шагами не имеет
  полноценного cleanup; push затрагивает также посторонние локальные теги.
  Нельзя запускать этот script для проверки задачи на рабочем репозитории.
- `.github/workflows/ci.yml` строит матрицу модулей, но не выключает go.work;
  запуск из каталога nested module не делает тест самостоятельным.
- Root `go.mod` содержит только x/sync, а внешние root tests импортируют jsonredact
  и другие workspace extensions. `GOWORK=off go test -mod=readonly ./...` падает
  на test-only dependency. Это не доказанная поломка обычного consumer build.
- Makefile запускает тесты по nested modules, но не проверяет опубликованный graph.
  README Requirements говорит Go 1.26+, а go.mod/go.work требуют Go 1.27.1.

## Конечный контракт и реализация

1. Разделить локальные фазы prepare → verify → publish. Prepare создаёт воспроизводимый
   candidate в изолированном временном checkout/каталоге и выдаёт точный список modules,
   версий и планируемых tags. Verify не создаёт remote refs и не требует публикации
   новой версии для разрешения её зависимостей. Publish — отдельное явное действие.
2. Разбирать go.mod структурно через Go tooling либо эквивалентный надёжный parser.
   Обновлять внутренние require независимо от прежней версии; различать точные
   repository module paths и похожие внешние prefixes. Учитывать direct/indirect
   requirements. В candidate отсутствуют local-path replaces и workspace overrides.
   Внешние зависимости не обновлять попутно.
3. Проверять набор ещё не опубликованных modules через временный локальный module
   proxy или эквивалентный механизм загрузки release artifacts. Dependency versions
   должны резолвиться как поставляемые artifacts, без replace на source directories.
   Обычного GOWORK=off недостаточно, если локальные replace продолжают маскировать graph.
4. Исправить самостоятельный запуск tests. Cross-module integration tests можно
   вынести в отдельный integration module с явными dependencies, оставив core unit
   tests независимыми от optional schema/OTel engines. Сохранить весь corpus и включить
   новый module в discovery/CI. Не удалять тесты ради зелёного isolated build и не
   втягивать optional extension dependencies в core implementation.
5. CI проверяет рабочий workspace и независимый candidate/consumer path.
   В release verification применять GOWORK=off, readonly manifests и изолированное
   разрешение artifacts, чтобы cached workspace или source replace не спасали сборку.
   Проверять все поставляемые модули и компиляцию examples; test-bearing examples
   исполнять. Сохранить race/lint проверки всего repository.
6. Подготовка/ошибка/отмена не меняют пользовательский branch, index, refs и файлы.
   Для publish предусмотреть только точный набор release tags и предсказуемый cleanup;
   не использовать push --tags. Проверки publish проводить в disposable local Git repo
   и local bare remote, никогда на origin проекта.
7. Согласовать README, go.mod/go.work и CI по минимальной Go-версии, не понижать
   версии вслепую. Clear break допустим; не делать compatibility release mode.
   Для major >=2 учитывать Go module path rules либо явно отклонять неподдерживаемый
   переход до генерации candidate; одного увеличения числа в tag недостаточно.

## Приёмка

- Fixture repository с root и несколькими submodules: старые разные версии,
  direct/indirect internal requires, single/group replace, внешняя похожая module path.
  Все внутренние зависимости candidate согласованы, внешние сохранены; результат
  повторного prepare идентичен для одинаковых source/version inputs.
- Negative tests обнаруживают stale internal version, missing candidate artifact,
  local-path replace и несовместимый module path до publish.
- Независимые root tests работают либо cross-module cases перенесены в явный
  integration module и запускаются там. Нет пропавших regression/acceptance scenarios.
- Smoke consumer импортирует core, build и optional extensions из staged artifacts;
  successful test не зависит от go.work и source checkout. Все manifests readonly.
- Failure-injection тесты подготовки/проверки и локальной публикации подтверждают
  сохранность исходного checkout и отсутствие посторонних pushed tags.
- Shell/подготовка работают на macOS и Linux без BSD-only sed assumptions.
- `make test`, `make lint`, самостоятельные проверки modules и candidate verification
  проходят; записаны точные команды и ограничения. Runtime performance benchmarks
  не требуются для изменения packaging.
- Ни реальный release, ни push, ни публикация module artifacts в ходе задачи
  не выполняются. Результат — готовый проверенный механизм и локальный candidate.

## Вне задачи

Публикация новой версии, изменение branch protection/remote settings, обновление
внешних зависимостей, создание package registry сервиса и переработка runtime API
за пределами уже запланированных task23–25.

## Результат

Две независимые приемки завершены: полнота 100% (20/20), подтвержденных незакрытых ошибок нет. Все 28 функций corpus сохранены; 12 release fixtures, test/lint 19 модулей, независимый staged candidate graph/race/lint/consumer PASS. Reports, точные команды и ограничения: `reports/task26-*.md` и логи. Публикация не выполнялась.

Коммит: `06c1444 fix: release pipeline`. Рабочее дерево после коммита чистое.
~~~~~~
