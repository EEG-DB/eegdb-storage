# Identity registry

[Documentation](../../../README.en.md#documentation) · [Research](README.md) · [简体中文](../../zh-CN/research/people.md)

The Go API supports standalone and shared registries. Use a new directory for schema 8 if your existing database has an older format. Server and embedded bindings use the same registry. See [backup and recovery](../manage/backup-restore.md).

Use the examples below with verified issuer and identifier pairs. Only keyed digests of these inputs and optional hints enter the registry. Actor and reason fields are stored verbatim. Hints suggest candidates for manual review. Merge decisions affect the entire registry, while reverse lookups stay within the current database. Undo restores original memberships. Close participating stores before the catalog.

Opening a shared database with `Open` keeps study and signal reads available offline. Identity operations return `ErrCatalogUnavailable` until reopened with the original catalog. An unrelated catalog returns `ErrCatalogMismatch`. Protect standalone backups as sensitive material. Keep shared catalogs outside database directories and back them up separately. To hand a standalone library to a server, import the original recordings into the server and re-register identities. A local Catalog mapping is never merged automatically.

## Standalone registry

Start with an open store and an existing study `s1`.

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

## Shared registry

Open two databases with the same catalog.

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
// Both stores share registry decisions.
```

Use `LookupPerson` for assignment state and `AssignmentHistory` for corrections. Unlink with the expected person and a reason before changing an identifier. `ResolvePeople` requires two root IDs. Pass true to merge the second into the first or false to mark distinct. Use `UndoMerge` with the decision ID. `Identity` reports the instance and optional catalog IDs.

[Duplicate detection](duplicates.md)
