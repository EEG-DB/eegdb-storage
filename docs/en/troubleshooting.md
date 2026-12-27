# Troubleshooting and status codes

[Guides](README.md) · [简体中文](../zh-CN/troubleshooting.md)

## Start with the symptom

| Symptom | First check | Next step |
| --- | --- | --- |
| Import works but opening fails to load a library | OS, architecture and `EEGDB_STORAGE_LIB` | Clear stale overrides and run [First recording](first-recording.md) with a matching wheel |
| Database busy | Check Studio, Server and scripts for an owner | Close the owner first. Use Server for shared access. Do not delete locks by hand |
| Empty list | Absolute path and instance ID from `research("identity")` | Check for a newly created namesake. Preserve both copies |
| Metadata version mismatch | Actual and expected versions in the error | Preserve the original directory and check [compatibility](manage.md) |
| No new file after writing | Read by index and check the flush interval | Call `flush(study_id)`, check errors and retain the WAL |
| Missing or misaligned samples | Inspect `spans`, rates, indices and time units | [Reconstruct by span](query.md) and split windows by rate |
| A saved value changed on reopen | Check `persist=True` and explicit overrides | Compare `get_config()` without `options`. [Precedence](configuration.md) |
| Freeze fails | Check `ready`, registration, splits and revisions | Follow the [freeze checklist](topics/research/datasets.md) and review labels after writes |

## Native status codes

Inspect `StorageError.code` in Python, the return value in C or `Exception.Data["StorageCode"]` in .NET. Zero indicates success. Go callers check the returned error.

| Code | Meaning and action |
| --- | --- |
| −1 | General failure. Keep the message and check permissions, disk space and settings |
| −2 | Invalid arguments. Check types, channels and bounds |
| −3 | Missing object. List available IDs |
| −4 | Conflict. Check revisions and state. Preserve copies on archive corruption |
| −5 | Budget or window count exceeded. Split the request |
| −6 | Cancelled. Check timeout and completed work |
| −7 | Unavailable or mismatched registry. Verify the catalog |
| −8 | Closed handle. Check lifetime |
| −9 | Busy. Check the directory owner |

Report versions, platform, a minimal synthetic example, steps and a redacted error message. Keep real recordings, identifiers, private labels and backups out of issue reports.
