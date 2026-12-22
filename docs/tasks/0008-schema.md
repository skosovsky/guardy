---
id: 0008
title: "Упростить генерацию JSON Schema"
status: blocked
priority: low
created: 2026-03-19
---

## Зачем

Чтобы схема соответствовала структуре Go без ручного дублирования.

## Что сделать

Упростить генерацию JSON Schema. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task8.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
**Техническое Задание (ТЗ): Модернизация библиотеки `guardy` (DX и Производительность)**

**Статус:** Утверждено к реализации.
**Архитектурные принципы:** Clean Break v2.0, Bring Your Own Types (BYOT), строгая изоляция ядра (Zero Core Dependencies).

---

### Раздел 1. Zod-like опыт для Structured Output (Генерация JSON Schema)
**Цель:** Избавить разработчиков от ручного написания JSON Schema в виде строк, обеспечив строгую синхронизацию между Go-структурами и правилами валидации LLM.
**Контур изменений:** СТРОГО в пределах `guardy/ext/jsonschema`. Ядро `guardy` не затрагивается.

**Требования:**
1. **Зависимости:** Добавить библиотеку `github.com/invopop/jsonschema` **только** в `guardy/ext/jsonschema/go.mod`. Корневой `go.mod` должен остаться нетронутым.
2. **Новый конструктор:** Реализовать функцию `NewValidatorFromStruct`, которая под капотом использует рефлексию для генерации схемы.
3. **Обработка ошибок:** Сохранить текущее поведение — при невалидном JSON возвращается `ActionRetry` с детальным `Feedback` (какие поля не совпали), чтобы LLM могла исправить ошибку.

**Контракт (`guardy/ext/jsonschema/jsonschema.go`):**
```go
// NewValidatorFromStruct generates a JSON schema from the provided Go struct
// and returns a Validator that enforces this schema.
// It uses github.com/invopop/jsonschema under the hood.
func NewValidatorFromStruct(v any) (*Validator, error) {
    schema := jsonschema.Reflect(v)
    schemaBytes, err := json.Marshal(schema)
    if err != nil {
        return nil, fmt.Errorf("failed to marshal generated schema: %w", err)
    }
    return NewJSONSchemaValidator(string(schemaBytes))
}
```

---

### Раздел 2. Защита от деградации потоковой валидации (Streaming Fallback)
**Цель:** Предотвратить вырождение алгоритма чанкирования (O(N) вызовов валидаторов) при обработке сплошного текста без разделителей (например, Base64, длинные URL, спам).
**Контур изменений:** Ядро, файл `guardy/stream.go`.

**Требования:**
1. Модифицировать логику `StreamPipeline` или функцию `findChunkSplit`.
2. Ввести параметр `MaxChunkSize` (например, 1024 или 2048 байт/рун по умолчанию).
3. **Алгоритм:** Если сканирование буфера с конца не находит безопасных разделителей (пунктуации/пробелов), а размер буфера превышает `MaxChunkSize`, алгоритм **обязан** принудительно отрезать чанк размером `MaxChunkSize`, а не откатываться к `return 1` (побайтовому чтению).
4. Опционально: добавить `WithMaxChunkSize(size int)` в качестве Option для `NewStreamPipeline`.

---

### Раздел 3. Закрепление контракта Thread-Safety (Godoc)
**Цель:** Защитить разработчиков от Data Races при конкурентном использовании пайплайнов.
**Контур изменений:** Ядро, файл `guardy/pipeline.go`.

**Требования:**
1. Явно зафиксировать жизненный цикл Pipeline (Паттерн Builder): мутабельная фаза конфигурации и иммутабельная фаза исполнения.
2. Добавить Godoc-комментарии к структуре `Pipeline` и методу `Use`.

**Контракт:**
```go
// Pipeline orchestrates the execution of multiple Validators.
//
// THREAD SAFETY:
// A Pipeline is safe for concurrent use (e.g., calling Run() from multiple goroutines)
// ONLY after it has been fully configured. Do not call Use() concurrently with Run().
type Pipeline struct { ... }

// Use appends middleware to the pipeline.
// This method mutates the pipeline state and is NOT thread-safe.
// It must be called during initialization before the pipeline is executed.
func (p *Pipeline) Use(m ...Middleware) *Pipeline { ... }
```

---

### Раздел 4. Definition of Done (Критерии приемки)

1. **Изоляция зависимостей (Clean Break):** Выполнение `cat guardy/go.mod` доказывает отсутствие сторонних библиотек. Зависимость `invopop/jsonschema` присутствует только в `guardy/ext/jsonschema/go.mod`.
2. **DX Тест (Zod-like):** Написан Unit-тест для `NewValidatorFromStruct`, где передается структура с тегами `jsonschema:"required,minLength=5"`, а на вход подается JSON с коротким полем. Тест должен вернуть `ActionRetry` с корректным текстом обратной связи.
3. **Performance Тест (Streaming):** Написан Unit-тест в `stream_test.go`, который подает на вход `StreamPipeline` сплошную строку из 10 000 символов `'A'` (без пробелов). Тест доказывает, что базовые валидаторы вызываются адекватное количество раз (в зависимости от `MaxChunkSize`), а не 10 000 раз.
4. **Linter & Godoc:** `golangci-lint` проходит без ошибок, комментарии о thread-safety присутствуют в сгенерированной документации.

Ты абсолютно прав! Каюсь, забыл. Это классическая ошибка бэкендера — написать крутую фичу и забыть рассказать о ней пользователям библиотеки.

Для инструмента, претендующего на идеальный **Developer Experience (DX)**, появление Zod-подобной валидации структур — это киллер-фича, которая должна быть на главной странице `README.md`, а гарантии потокобезопасности должны быть явно прописаны, чтобы никто не ломал продакшен.

Дополняю наше ТЗ недостающим (и очень важным) разделом.

---

### Раздел 5. Developer Experience (DX): README и Examples

**Цель:** Сделать порог входа в библиотеку минимальным и наглядно показать новый, идиоматичный способ работы со схемами и пайплайнами.
**Контур изменений:** `guardy/README.md`, `guardy/examples/`

**Требования:**

#### 5.1. Обновление `guardy/README.md`
1. **Секция "Structured Output / JSON Schema":** Добавить яркий пример использования `ext/jsonschema.NewValidatorFromStruct`. Показать разницу: "Вместо написания сырого JSON — используйте Go-структуры с тегами".
   *Пример для README:*
   ```go
   type User struct {
       Name string `json:"name" jsonschema:"required"`
       Age  int    `json:"age" jsonschema:"minimum=18"`
   }

   // guardy автоматически сгенерирует схему и провалидирует ответ LLM
   validator, _ := jsonschemaext.NewValidatorFromStruct(&User{})
   ```
2. **Секция "Thread Safety":** Добавить блок с предупреждением (Warning) о том, что `pipeline.Use()` мутирует состояние и его нельзя вызывать конкурентно, в отличие от `pipeline.Run()` и `pipeline.Stream()`.

#### 5.2. Новый пример в `guardy/examples/`
1. Создать новую директорию `guardy/examples/struct_validation/`.
2. Написать `main.go`, который демонстрирует полный цикл:
   * Объявление структуры с тегами `jsonschema`.
   * Создание валидатора `NewValidatorFromStruct`.
   * Имитация невалидного ответа от LLM (например, `{"name": "Ivan", "age": 12}`).
   * Демонстрация того, как `guardy` возвращает `ActionRetry` и генерирует `Feedback` вида *"age must be >= 18"*.
3. Убедиться, что пример запускается автономно (имеет свой `go.mod`, ссылающийся на локальные копии `guardy` и `guardy/ext/jsonschema` через `replace`).

#### Обновление Definition of Done (Критерии приемки)
5. **DX-аудит:** Раздел `README.md` обновлен, новый пример добавлен в папку `examples`. Вызов `go run .` в папке `examples/struct_validation` успешно выполняется и выводит в консоль наглядный пример перехвата ошибки схемы.

---

Вот теперь ТЗ по `guardy` действительно **полное**. Берем в работу! 🚀
~~~~~~
