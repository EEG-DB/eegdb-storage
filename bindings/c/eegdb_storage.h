#ifndef EEGDB_STORAGE_C_H
#define EEGDB_STORAGE_C_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct eegdb_storage_client eegdb_storage_client;

/* Functions return 0 on success and -1 on failure. Error strings and returned
 * JSON/sample buffers are owned by the caller and released with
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
int eegdb_storage_client_export_edf(eegdb_storage_client *client,
                                    const char *study_id,
                                    const char *output_path,
                                    char **result_json, char **error);

int eegdb_storage_client_append_events_json(eegdb_storage_client *client,
                                            const char *study_id,
                                            const char *events_json,
                                            char **error);
int eegdb_storage_client_query_events_json(eegdb_storage_client *client,
                                           const char *study_id,
                                           const char *filter_json,
                                           char **json, char **error);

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

#ifdef __cplusplus
}
#endif

#endif
