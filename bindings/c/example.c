#include "eegdb_storage.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static int report_error(const char *operation, int status, char *error) {
  if (status == 0) {
    return 0;
  }
  fprintf(stderr, "%s: %s\n", operation,
          error != NULL ? error : "unknown storage error");
  eegdb_storage_client_free(error);
  return 1;
}

int main(int argc, char **argv) {
  eegdb_storage_client *client = NULL;
  char *error = NULL;
  char *json = NULL;
  char study_id[64];
  int16_t input[] = {120, -30, 42, 7};
  int16_t *output = NULL;
  size_t output_count = 0;
  int status;

  if (argc != 2) {
    fprintf(stderr, "usage: %s DATABASE_DIRECTORY\n", argv[0]);
    return 2;
  }
  (void)snprintf(study_id, sizeof(study_id), "c-sdk-%ld", (long)getpid());

  status = eegdb_storage_client_list_studies_json(NULL, &json, &error);
  if (status != EEGDB_STORAGE_ERROR || error == NULL) {
    fprintf(stderr, "invalid-client call did not return the documented error\n");
    eegdb_storage_client_free(error);
    return 1;
  }
  eegdb_storage_client_free(error);
  error = NULL;

  status = eegdb_storage_client_open(argv[1], &client, &error);
  if (report_error("open", status, error)) return 1;

  char study_json[512];
  (void)snprintf(study_json, sizeof(study_json),
                 "{\"study_id\":\"%s\",\"name\":\"C SDK example\","
                 "\"channels\":[{\"channel_id\":0,\"label\":\"C3\","
                 "\"sample_rate\":256,\"data_type\":1}]}",
                 study_id);
  status = eegdb_storage_client_create_study_json(client, study_json, &error);
  if (report_error("create study", status, error)) goto fail;

  status = eegdb_storage_client_write_int16(client, study_id, 0, 0, input,
                                             sizeof(input) / sizeof(input[0]),
                                             &error);
  if (report_error("write samples", status, error)) goto fail;
  status = eegdb_storage_client_flush(client, study_id, &error);
  if (report_error("flush", status, error)) goto fail;

  status = eegdb_storage_client_read_int16(client, study_id, 0, 0, 4,
                                            &output, &output_count, &error);
  if (report_error("read samples", status, error)) goto fail;
  if (output_count != sizeof(input) / sizeof(input[0]) ||
      memcmp(output, input, sizeof(input)) != 0) {
    fprintf(stderr, "read samples did not match the written values\n");
    goto fail;
  }
  printf("study %s: %zu samples", study_id, output_count);
  for (size_t i = 0; i < output_count; ++i) printf(" %d", output[i]);
  putchar('\n');
  eegdb_storage_client_free(output);
  output = NULL;

  status = eegdb_storage_client_get_study_json(client, study_id, &json, &error);
  if (report_error("read study metadata", status, error)) goto fail;
  printf("study JSON: %s\n", json);
  eegdb_storage_client_free(json);

  status = eegdb_storage_client_close(&client, &error);
  if (report_error("close", status, error)) return 1;
  return 0;

fail:
  eegdb_storage_client_free(output);
  eegdb_storage_client_free(json);
  if (client != NULL) {
    char *close_error = NULL;
    (void)eegdb_storage_client_close(&client, &close_error);
    eegdb_storage_client_free(close_error);
  }
  return 1;
}
