---
id: 0005
title: "Передавать метаданные и контекст между фазами"
status: blocked
priority: low
created: 2026-03-06
---

## Зачем

Чтобы связывать результаты проверок с контекстом запроса.

## Что сделать

Передавать метаданные и контекст между фазами. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task5.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
Техническое задание (ТЗ): Guardy v2 (Enterprise AI Safety Engine)
📌 Общие положения
Цель: Расширить движок пайплайнов для поддержки богатого контекста (Metadata), неблокирующего аудита (Shadow Mode), быстрого пропуска (Fast-Pass) и потоковой цензуры "из коробки".
Ограничения: Обратная совместимость НЕ нужна (Breaking Changes во всех интерфейсах).

🛠 Задача 1: Богатый контекст (Структура Input)
Проблема: Валидаторы принимали голую строку, из-за чего в них невозможно было прокинуть ID пользователя, историю диалога или системные метаданные для сложных LLM-проверок.
Где: guardy/validator.go, guardy/pipeline.go, guardy/stream.go

Действия:

Создать новую структуру Input (в validator.go или types.go):

Go
type Input struct {
    Data     string         // Основной текст для проверки
    Metadata map[string]any // Контекст (опционально)
}
Изменить сигнатуру главного интерфейса Validator:

Go
// Было: Validate(ctx context.Context, input string) (*Report, error)
Validate(ctx context.Context, input *Input) (*Report, error)
Обновить сигнатуры методов Pipeline.Run и GuardWriter.Write:

В Pipeline.Run передавать *Input вместо string.

В GuardWriter (поскольку он реализует io.Writer и работает с []byte) внутри метода Write на лету конструировать &Input{Data: string(p)} перед вызовом пайплайна (метаданные можно передавать в конструктор NewGuardWriter).

🛠 Задача 2: Расширение State Machine (Audit & FastPass)
Проблема: Движок умел только блокировать (Block), пропускать (Pass) или изменять (Redact). Не было режима аудита и быстрого прерывания на успех.
Где: guardy/validator.go (или файл с типами Action), guardy/pipeline.go

Действия:

Добавить новые константы Action:

Go
const (
    ActionAudit    Action = "audit"     // Логируем, но не блокируем
    ActionFastPass Action = "fast_pass" // Немедленный успех, пропускаем остальные проверки
)
Изменить логику обхода графа в Pipeline.Run (и runTier):

Логика Audit: Если валидатор вернул ActionAudit, мы добавляем его Report в итоговый массив Results, НО не помечаем итоговый статус пайплайна как заблокированный (он остается успешным) и не прерываем выполнение (даже если включен WithFailFast).

Логика FastPass: Если валидатор вернул ActionFastPass, мы немедленно прерываем выполнение текущего тира (runTier) и всех последующих тиров. Метод Run сразу возвращает итоговый успешный результат, прикрепив этот репорт.

🛠 Задача 3: Поддержка ActionRedact в стандартных валидаторах
Проблема: Механизм Redact в ядре есть, но стандартные регулярки (ext/regex.go) и блеклисты (ext/wordlist.go) умели только возвращать ActionBlock.
Где: guardy/ext/regex.go, guardy/ext/wordlist.go

Действия:

Ввести паттерн опций (Options) для конструкторов стандартных валидаторов:

Go
type ValidatorOption func(*baseValidatorConfig)

func WithRedaction(replacement string) ValidatorOption { ... }
Обновить RegexValidator:

Если опция WithRedaction не задана -> при совпадении возвращать ActionBlock.

Если опция задана (например, ***) -> использовать re.ReplaceAllString(input.Data, replacement). Если текст изменился, возвращать ActionRedact и помещать зацензуренный текст в поле Report.CleanText.

Обновить WordlistValidator:

Сделать то же самое: заменять запрещенные слова на строку replacement и возвращать ActionRedact.

Примечание: Менять сам GuardWriter для этого не нужно! Он уже написан так, что если получает ActionRedact с CleanText, то подменяет оригинальный чанк.

🛠 Задача 4: Обновление тестов и примеров
Поскольку это мажорное обновление, старый код не скомпилируется.

Действия:

Починить все внутренние тесты в guardy и guardy/ext, заменив передачу string на &guardy.Input{Data: "..."}.

Добавить юнит-тест TestPipeline_ActionAudit: убедиться, что при ActionAudit пайплайн не падает и итоговый статус Pass.

Добавить юнит-тест TestPipeline_ActionFastPass: убедиться, что при срабатывании FastPass в Tier 1, валидаторы из Tier 2 вообще не вызываются.

Добавить юнит-тест в ext на WithRedaction: убедиться, что возвращается ActionRedact и CleanText содержит маску.

Обновить примеры в папке guardy/examples/ под новый интерфейс Input.

✅ Критерии приемки (Definition of Done)
Библиотека guardy собирается без ошибок (go build ./...).

Все тесты (go test ./... -race) проходят, включая новые тесты на Audit и FastPass.

Стандартные валидаторы (Regex/Wordlist) поддерживают динамическую замену текста (Redact).

Интерфейс Validator теперь принимает *Input с полем Metadata.
~~~~~~
