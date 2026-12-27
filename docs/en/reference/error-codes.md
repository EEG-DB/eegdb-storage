# Native status codes

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/error-codes.md)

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

[Troubleshoot by symptom](../manage/troubleshooting.md)
