# 人员登记 / Identity registry

两条 Study 是否属于同一个人，取决于经过核验的签发方和编号。Go 的 `Store.People()` 提供人员登记、跨库复核和纠错。调用方负责核验签发方、标识和操作人。服务端为各库传入同一个 Catalog，按登录会话控制访问。

**格式边界**　新库使用元数据版本 8，不能直接打开旧版库或恢复其备份。请在新目录试用，保留原始数据。共享 Catalog 的格式版本独立编号，当前为 1。

## 独立登记

`storage.Open(path)` 新建独立库。登记、操作历史及摘要密钥在 `meta/meta.db` 中。以下 Go 代码假设已打开 `store`、创建了 Study `s1`，并有可用的 `ctx`。

```go
people := store.People()
link, err := people.LinkStudy(ctx, "s1", "reviewer", storage.Identifier{
    Issuer: "site-A", Value: "verified-42", Hint: "candidate-group-7",
})
if err != nil {
    return err
}
ids, err := people.PersonStudies(ctx, link.PersonID)
if err != nil {
    return err
}
fmt.Println(link.State, ids)
```

- 签发方和标识去除首尾空白后区分大小写。重复登记同一组合返回同一人员。标识与候选线索分别使用 HMAC-SHA256 摘要。首次登记的可选线索仅供复核。请勿在操作人或理由字段写入原始标识，这些字段按原文存储。
- `LookupPerson(ctx, study)` 返回 `unassigned`、`linked` 或 `needs_review`。不同标识拥有相同线索时返回候选人员 ID。关联到其他标识前须调用 `UnlinkStudy(ctx, study, expectedPerson, operator, reason)`。通过 `AssignmentHistory(ctx, study)` 查看原始归属和纠错。
- `ResolvePeople(ctx, operator, storage.Resolution{Person: a, Other: b, Reason: reason}, merge)` 要求两个当前的根人员 ID。`false` 表示确认不同，`true` 将 b 并入 a。`UndoMerge(ctx, decisionID, operator, reason)` 撤销指定合并，恢复原始归属，包括合并期间登记的记录。`PersonHistory(ctx, person)` 返回直接涉及该 ID 的复核和撤销记录。

## 共享登记

```go
catalog, err := storage.OpenCatalog("./catalog")
if err != nil {
    return err
}
defer catalog.Close()
a, err := storage.OpenWithCatalog("./study-a", catalog)
if err != nil {
    return err
}
defer a.Close()
b, err := storage.OpenWithCatalog("./study-b", catalog)
if err != nil {
    return err
}
defer b.Close()
// a.People() 与 b.People() 共享人员和复核记录。
```

将 Catalog 目录放在各数据库之外。关闭单库不影响其他库。共享时，合并、区分、撤销会影响整个登记目录，反查 Study 只返回当前库的有效记录。`store.Identity()` 返回持久化的 `InstanceID` 和 `CatalogID`，独立库的后者为空。移动已关闭的库保留实例 ID，同名新库获得新 ID。删除后重新创建同名 Study 也不会沿用原关联。

| 场景 | 用 `errors.Is` 判断 |
| --- | --- |
| 共享库用 `Open` 离线重开，或 Catalog 已关闭、路径失效 | 人员操作返回 `ErrCatalogUnavailable`。仍可读取 Study 和信号。恢复后用原 Catalog 重新打开 |
| 传入另一份 Catalog，或尝试将独立库改绑为共享库 | `ErrCatalogMismatch` |
| 缺少必填来源、操作人或纠错理由 | `ErrInvalidArgument` |
| Study 或待复核人员不存在 | `ErrNotFound` |
| 改绑冲突、复核使用非根 ID 或合并已撤销 | `ErrConflict` |
| Store 已关闭 | `ErrClosed` |

单库备份会包含独立登记和密钥，需按敏感数据保管。共享库的单库备份不包含外部 Catalog。通过 `BackupDeployment` 协调 Catalog 和关联库。见[恢复范围](operations/backup.md)。

## English

The Go API supports standalone and shared registries. Metadata schema 8 requires a new database. Server and embedded bindings use the same registry. See [backup and recovery](operations/backup.md).

Use the examples above with verified issuer and identifier pairs. Only keyed digests of these inputs and optional hints enter the registry. Actor and reason fields are stored verbatim. Hints suggest candidates for manual review. Merge decisions affect the entire registry, while reverse lookups stay within the current database. Undo restores original memberships. Close participating stores before the catalog.

Opening a shared database with `Open` keeps study and signal reads available offline. Identity operations return `ErrCatalogUnavailable` until reopened with the original catalog. An unrelated catalog returns `ErrCatalogMismatch`. Protect standalone backups as sensitive material. Keep shared catalogs outside database directories and back them up separately. To hand a standalone library to a server, import the original recordings into the server and re-register identities. A local Catalog mapping is never merged automatically.

[下一步，比较来源与信号 / Duplicate detection](research/fingerprint.md) · [文档目录 / Guides](README.md)
