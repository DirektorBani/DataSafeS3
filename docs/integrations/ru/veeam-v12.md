**[English](../en/veeam-v12.md)** | Русский

# Veeam Backup & Replication v12

Отдельный бакет DataSafeS3 как S3-совместимый неизменяемый репозиторий.

## Бакет

1. В консоли откройте **Бакеты → Бакет неизменяемых копий**.
2. Выберите **Veeam Backup & Replication v12**, режим **Compliance** или **Governance** и срок хранения.
3. Мастер включает версионирование и Object Lock, записывает правила жизненного цикла (отмена незавершённых составных загрузок через 7 дней, удаление нетекущих версий через 30 дней с сохранением 3 более новых) и шаблон политики бакета.

Вручную:

- Создайте бакет с включённым Object Lock.
- Оставьте версионирование **Enabled**.
- Задайте срок хранения по умолчанию.
- Добавьте lifecycle: `AbortIncompleteMultipartUpload` 7 дней, `NoncurrentVersionExpiration` 30 дней.

## Veeam

1. Добавьте репозиторий типа **Object storage → S3 Compatible**.
2. Адрес: `https://datasafe.example.com` (path-style). Регион: `us-east-1`.
3. Используйте отдельный ключ доступа, не корневой ключ установки.
4. Включите **Make backups immutable** и согласуйте срок с retention бакета.
5. Подключите репозиторий, выполните задание копирования и учебное восстановление.

Исходники и пакеты: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).

## Проверки

- `GET /bucket?object-lock` показывает включённый Object Lock.
- Удаление защищённой точки восстановления отклоняется до конца срока хранения.
- Тесты совместимости: `go test ./internal/api/s3/ -run TestBackupWorkflowCompatibility`.
