# Troubleshooting

[Documentation](../../../README.en.md#documentation) · [Manage databases](README.md) · [简体中文](../../zh-CN/manage/troubleshooting.md)

## Start with the symptom

| Symptom | First check | Next step |
| --- | --- | --- |
| Import works but opening fails to load a library | OS, architecture and `EEGDB_STORAGE_LIB` | Clear stale overrides and run [First recording](../get-started/python.md) with a matching wheel |
| Database busy | Check Studio, Server and scripts for an owner | Close the owner first. Use Server for shared access. Do not delete locks by hand |
| Empty list | Absolute path and instance ID from `research("identity")` | Check for a newly created namesake. Preserve both copies |
| Metadata version mismatch | Actual and expected versions in the error | Preserve the original directory and check [compatibility](backup-restore.md#compatibility) |
| No new file after writing | Read by index and check the flush interval | Call `flush(study_id)`, check errors and retain the WAL |
| Missing or misaligned samples | Inspect `spans`, rates, indices and time units | [Reconstruct by span](../query-data/README.md) and split windows by rate |
| A saved value changed on reopen | Check `persist=True` and explicit overrides | Compare `get_config()` without `options`. [Precedence](configuration.md) |
| Freeze fails | Check `ready`, registration, splits and revisions | Follow the [freeze checklist](../research/datasets.md) and review labels after writes |

[Look up status codes](../reference/error-codes.md)
