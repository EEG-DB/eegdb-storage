#ifndef EEGDB_STORAGE_C_H
#define EEGDB_STORAGE_C_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct eegdb_storage_client eegdb_storage_client;
typedef struct eegdb_edb_reader eegdb_edb_reader;

enum {
  EEGDB_STORAGE_OK = 0,
  EEGDB_STORAGE_ERROR = -1,
  EEGDB_STORAGE_IMPORT_INCOMPLETE = 1
};

/* Functions return EEGDB_STORAGE_OK on success and EEGDB_STORAGE_ERROR on
 * failure. EDF import also returns EEGDB_STORAGE_IMPORT_INCOMPLETE when a
 * resumable partial import is returned in result_json. Error strings and
 * returned JSON/sample buffers are owned by the caller and released with
 * eegdb_storage_client_free(). */
int eegdb_storage_client_open(const char *path, eegdb_storage_client **out,
                              char **error);
int eegdb_storage_client_close(eegdb_storage_client **client, char **error);
void eegdb_storage_client_free(void *ptr);

int eegdb_storage_client_create_study_json(eegdb_storage_client *client,
                                           const char *study_json,
                                           char **error);
int eegdb_storage_client_update_study_json(eegdb_storage_client *client,
                                           const char *study_json,
                                           char **error);
int eegdb_storage_client_delete_study(eegdb_storage_client *client,
                                      const char *study_id, char **error);
int eegdb_storage_client_get_study_json(eegdb_storage_client *client,
                                        const char *study_id, char **json,
                                        char **error);
int eegdb_storage_client_list_studies_json(eegdb_storage_client *client,
                                           char **json, char **error);

int eegdb_storage_client_import_edf(eegdb_storage_client *client,
                                    const char *path,
                                    const char *attributes_json,
                                    char **result_json, char **error);
int eegdb_storage_client_resume_edf_import(eegdb_storage_client *client,
                                           const char *job_id,
                                           char **result_json, char **error);
int eegdb_storage_client_list_edf_import_jobs_json(
    eegdb_storage_client *client, char **json, char **error);
int eegdb_storage_client_cancel_edf_import(eegdb_storage_client *client,
                                           const char *job_id, char **error);
int eegdb_storage_client_export_edf(eegdb_storage_client *client,
                                    const char *study_id,
                                    const char *output_path,
                                    char **result_json, char **error);
int eegdb_storage_client_export_edf_start(eegdb_storage_client *client,
                                          const char *study_id,
                                          const char *output_path,
                                          uint64_t *job_id, char **error);
int eegdb_storage_client_export_edf_status_json(eegdb_storage_client *client,
                                                uint64_t job_id, char **json,
                                                char **error);
int eegdb_storage_client_export_edf_poll(eegdb_storage_client *client,
                                         uint64_t job_id, char **result_json,
                                         int *done, char **error);
int eegdb_storage_client_cancel_edf_export(eegdb_storage_client *client,
                                           uint64_t job_id, char **error);

int eegdb_storage_client_append_events_json(eegdb_storage_client *client,
                                            const char *study_id,
                                            const char *events_json,
                                            char **error);
int eegdb_storage_client_query_events_json(eegdb_storage_client *client,
                                           const char *study_id,
                                           const char *filter_json,
                                           char **json, char **error);
int eegdb_storage_client_query_signal_snapshot_json(
    eegdb_storage_client *client, const char *study_id, uint64_t start_index,
    uint64_t end_index, char **json, char **error);
int eegdb_storage_client_query_signal_snapshot_start(
    eegdb_storage_client *client, const char *study_id, uint64_t start_index,
    uint64_t end_index, uint64_t *job_id, char **error);
int eegdb_storage_client_query_signal_snapshot_poll(
    eegdb_storage_client *client, uint64_t job_id, char **result_json,
    int *done, char **error);
int eegdb_storage_client_cancel_signal_snapshot(eegdb_storage_client *client,
                                                uint64_t job_id, char **error);

int eegdb_storage_client_scan_quality_json(eegdb_storage_client *client,
                                           const char *study_id,
                                           const char *options_json,
                                           char **json, char **error);
int eegdb_storage_client_scan_quality_start(eegdb_storage_client *client,
                                            const char *study_id,
                                            const char *options_json,
                                            uint64_t *job_id, char **error);
int eegdb_storage_client_scan_quality_poll(eegdb_storage_client *client,
                                           uint64_t job_id, char **result_json,
                                           int *done, char **error);
int eegdb_storage_client_cancel_quality_scan(eegdb_storage_client *client,
                                             uint64_t job_id, char **error);
int eegdb_storage_client_query_quality_annotations_json(
    eegdb_storage_client *client, const char *filter_json, char **json,
    char **error);
int eegdb_storage_client_query_quality_overview_json(
    eegdb_storage_client *client, const char *filter_json, char **json,
    char **error);
int eegdb_storage_client_quality_summaries_json(eegdb_storage_client *client,
                                                const char *study_id,
                                                char **json, char **error);
int eegdb_storage_client_quality_score_json(eegdb_storage_client *client,
                                            const char *filter_json,
                                            char **json, char **error);
int eegdb_storage_client_add_quality_annotation_json(
    eegdb_storage_client *client, const char *annotation_json, char **json,
    char **error);
int eegdb_storage_client_update_quality_annotation_json(
    eegdb_storage_client *client, const char *annotation_json, char **json,
    char **error);
int eegdb_storage_client_delete_quality_annotation(
    eegdb_storage_client *client, const char *study_id, int64_t annotation_id,
    char **error);

int eegdb_storage_client_write_int16(eegdb_storage_client *client,
                                     const char *study_id, uint16_t channel_id,
                                     uint64_t start_index, const int16_t *values,
                                     size_t count, char **error);
int eegdb_storage_client_write_int24(eegdb_storage_client *client,
                                     const char *study_id, uint16_t channel_id,
                                     uint64_t start_index, const int32_t *values,
                                     size_t count, char **error);
int eegdb_storage_client_write_float32(eegdb_storage_client *client,
                                       const char *study_id,
                                       uint16_t channel_id,
                                       uint64_t start_index,
                                       const float *values, size_t count,
                                       char **error);
int eegdb_storage_client_write_float64(eegdb_storage_client *client,
                                       const char *study_id,
                                       uint16_t channel_id,
                                       uint64_t start_index,
                                       const double *values, size_t count,
                                       char **error);
int eegdb_storage_client_write_int64(eegdb_storage_client *client,
                                     const char *study_id, uint16_t channel_id,
                                     uint64_t start_index, const int64_t *values,
                                     size_t count, char **error);

int eegdb_storage_client_read_int16(eegdb_storage_client *client,
                                    const char *study_id, uint16_t channel_id,
                                    uint64_t start_index, uint64_t end_index,
                                    int16_t **values, size_t *count,
                                    char **error);
int eegdb_storage_client_read_int24(eegdb_storage_client *client,
                                    const char *study_id, uint16_t channel_id,
                                    uint64_t start_index, uint64_t end_index,
                                    int32_t **values, size_t *count,
                                    char **error);
int eegdb_storage_client_read_float32(eegdb_storage_client *client,
                                      const char *study_id,
                                      uint16_t channel_id,
                                      uint64_t start_index, uint64_t end_index,
                                      float **values, size_t *count,
                                      char **error);
int eegdb_storage_client_read_float64(eegdb_storage_client *client,
                                      const char *study_id,
                                      uint16_t channel_id,
                                      uint64_t start_index, uint64_t end_index,
                                      double **values, size_t *count,
                                      char **error);
int eegdb_storage_client_read_int64(eegdb_storage_client *client,
                                    const char *study_id, uint16_t channel_id,
                                    uint64_t start_index, uint64_t end_index,
                                    int64_t **values, size_t *count,
                                    char **error);

int eegdb_storage_client_flush(eegdb_storage_client *client,
                               const char *study_id, char **error);
int eegdb_storage_client_check_integrity(eegdb_storage_client *client,
                                         int quick, char **report_json,
                                         char **error);
int eegdb_storage_client_check_integrity_start(eegdb_storage_client *client,
                                               int quick, uint64_t *job_id,
                                               char **error);
int eegdb_storage_client_check_integrity_poll(eegdb_storage_client *client,
                                              uint64_t job_id,
                                              char **report_json, int *done,
                                              char **error);
int eegdb_storage_client_cancel_integrity_check(
    eegdb_storage_client *client, uint64_t job_id, char **error);

int eegdb_edb_reader_open(const char *path, eegdb_edb_reader **out,
                          char **error);
int eegdb_edb_reader_close(eegdb_edb_reader **reader, char **error);
int eegdb_edb_reader_channels_json(eegdb_edb_reader *reader, char **json,
                                   char **error);
int eegdb_edb_reader_read_int16(eegdb_edb_reader *reader, uint16_t channel_id,
                                uint64_t start_index, uint64_t end_index,
                                int16_t **values, size_t *count, char **error);
int eegdb_edb_reader_read_int24(eegdb_edb_reader *reader, uint16_t channel_id,
                                uint64_t start_index, uint64_t end_index,
                                int32_t **values, size_t *count, char **error);
int eegdb_edb_reader_read_float32(eegdb_edb_reader *reader,
                                  uint16_t channel_id, uint64_t start_index,
                                  uint64_t end_index, float **values,
                                  size_t *count, char **error);
int eegdb_edb_reader_read_float64(eegdb_edb_reader *reader,
                                  uint16_t channel_id, uint64_t start_index,
                                  uint64_t end_index, double **values,
                                  size_t *count, char **error);
int eegdb_edb_reader_read_int64(eegdb_edb_reader *reader, uint16_t channel_id,
                                uint64_t start_index, uint64_t end_index,
                                int64_t **values, size_t *count, char **error);

#ifdef __cplusplus
}
#endif

#endif
