#define _POSIX_C_SOURCE 200809L
#include "eegdb_storage.h"

#include <dirent.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

typedef struct {
  eegdb_storage_client *client;
  int failed;
} worker_args;

static int fail(const char *message, char *error) {
  fprintf(stderr, "%s: %s\n", message,
          error != NULL ? error : "unexpected result");
  eegdb_storage_client_free(error);
  return 1;
}

#define CHECK(call, message)                         \
  do {                                               \
    if ((call) != EEGDB_STORAGE_OK)                  \
      return fail((message), error);                 \
  } while (0)

static int expect_error(int status, char **error, const char *message) {
  if (status >= 0 || *error == NULL)
    return fail(message, *error);
  eegdb_storage_client_free(*error);
  *error = NULL;
  return 0;
}

static void *list_worker(void *opaque) {
  worker_args *args = (worker_args *)opaque;
  for (int i = 0; i < 20; ++i) {
    char *json = NULL, *error = NULL;
    if (eegdb_storage_client_list_studies_json(args->client, &json, &error) !=
            EEGDB_STORAGE_OK ||
        json == NULL) {
      args->failed = 1;
      eegdb_storage_client_free(error);
      eegdb_storage_client_free(json);
      return NULL;
    }
    eegdb_storage_client_free(json);
  }
  return NULL;
}

static void pause_poll(void) {
  const struct timespec delay = {0, 1000000};
  (void)nanosleep(&delay, NULL);
}

static int wait_snapshot(eegdb_storage_client *client, uint64_t job) {
  for (int i = 0; i < 1000; ++i) {
    char *json = NULL, *error = NULL;
    int done = 0;
    if (eegdb_storage_client_query_signal_snapshot_poll(
            client, job, &json, &done, &error) != EEGDB_STORAGE_OK)
      return fail("poll snapshot", error);
    if (done) {
      int bad = json == NULL || strstr(json, "channels") == NULL;
      eegdb_storage_client_free(json);
      return bad ? fail("snapshot result", NULL) : 0;
    }
    eegdb_storage_client_free(json);
    pause_poll();
  }
  return fail("snapshot timeout", NULL);
}

static int wait_integrity(eegdb_storage_client *client, uint64_t job, int cancelling) {
  for (int i = 0; i < 1000; ++i) {
    char *json = NULL, *error = NULL;
    int done = 0;
    int status = eegdb_storage_client_check_integrity_poll(client, job, &json, &done, &error);
    /* A short check can finish before the cancellation request arrives. */
    if (cancelling && status == EEGDB_STORAGE_CANCELLED && done && !json)
      return expect_error(status, &error, "cancel integrity");
    if (status != EEGDB_STORAGE_OK) return fail("poll integrity", error);
    if (done) {
      int bad = json == NULL || strstr(json, "\"ok\":true") == NULL;
      eegdb_storage_client_free(json);
      return bad ? fail("integrity result", NULL) : 0;
    }
    eegdb_storage_client_free(json);
    pause_poll();
  }
  return fail("integrity timeout", NULL);
}

static int find_edb(const char *database, char *path, size_t size) {
  char directory_path[4096];
  (void)snprintf(directory_path, sizeof(directory_path), "%s/sstables",
                 database);
  DIR *directory = opendir(directory_path);
  if (directory == NULL) return 1;
  struct dirent *entry;
  int found = 0;
  while ((entry = readdir(directory)) != NULL) {
    size_t length = strlen(entry->d_name);
    if (length > 4 && strcmp(entry->d_name + length - 4, ".edb") == 0) {
      int written = snprintf(path, size, "%s/%s", directory_path,
                             entry->d_name);
      found = written > 0 && (size_t)written < size;
      if (found) break;
    }
  }
  closedir(directory);
  return found ? 0 : 1;
}

static int test_edb_reader(const char *database) {
  char path[4096], *json = NULL, *error = NULL;
  eegdb_edb_reader *reader = NULL;
  int16_t *i16 = NULL;
  int32_t *i24 = NULL;
  float *f32 = NULL;
  double *f64 = NULL;
  int64_t *i64 = NULL;
  size_t count = 0;
  if (find_edb(database, path, sizeof(path)) != 0)
    return fail("find EDB", NULL);
  CHECK(eegdb_edb_reader_open(path, &reader, &error), "open EDB");
  CHECK(eegdb_edb_reader_channels_json(reader, &json, &error), "EDB channels");
  if (json == NULL || strstr(json, "I64") == NULL)
    return fail("EDB channel JSON", NULL);
  eegdb_storage_client_free(json);
  CHECK(eegdb_edb_reader_read_int16(reader, 0, 0, 4, &i16, &count, &error),
        "EDB int16");
  if (count != 4 || i16[1] != -2) return fail("EDB int16 values", NULL);
  eegdb_storage_client_free(i16);
  CHECK(eegdb_edb_reader_read_float32(reader, 1, 0, 3, &f32, &count, &error),
        "EDB float32");
  if (count != 3 || f32[1] != -2.25f) return fail("EDB float32 values", NULL);
  eegdb_storage_client_free(f32);
  CHECK(eegdb_edb_reader_read_int24(reader, 2, 0, 3, &i24, &count, &error),
        "EDB int24");
  if (count != 3 || i24[0] != -8388608) return fail("EDB int24 values", NULL);
  eegdb_storage_client_free(i24);
  CHECK(eegdb_edb_reader_read_float64(reader, 3, 0, 3, &f64, &count, &error),
        "EDB float64");
  if (count != 3 || f64[0] != 1.125) return fail("EDB float64 values", NULL);
  eegdb_storage_client_free(f64);
  CHECK(eegdb_edb_reader_read_int64(reader, 4, 0, 5, &i64, &count, &error),
        "EDB int64");
  if (count != 5 || i64[3] != 12 || i64[4] != 13)
    return fail("EDB int64 values", NULL);
  eegdb_storage_client_free(i64);
  CHECK(eegdb_edb_reader_close(&reader, &error), "close EDB");
  CHECK(eegdb_edb_reader_close(&reader, &error), "idempotent EDB close");
  return 0;
}

int main(int argc, char **argv) {
  enum { THREADS = 4 };
  pthread_t threads[THREADS];
  worker_args workers[THREADS];
  eegdb_storage_client *client = NULL;
  char *json = NULL, *error = NULL;
  uint64_t job = 0;
  size_t count = 0;
  int status;
  int16_t a16[] = {1, -2, 3, -4}, *r16 = NULL;
  float af32[] = {1.5f, -2.25f, 3.75f}, *rf32 = NULL;
  int32_t a24[] = {-8388608, 0, 8388607}, *r24 = NULL;
  double af64[] = {1.125, -2.5, 3.75}, *rf64 = NULL;
  int64_t a64[] = {-(INT64_C(1) << 40), 0, INT64_C(1) << 40},
          b64[] = {12, 13}, *r64 = NULL;

  if (argc == 3 && strcmp(argv[1], "--fixture") == 0) {
    CHECK(eegdb_storage_client_open(argv[2], &client, &error), "fixture");
    void *data = NULL;
    size_t bytes = 0;
    CHECK(eegdb_storage_client_check_integrity_start(client, 0, &job, &error), "start check");
    CHECK(eegdb_storage_client_cancel_integrity_check(client, job, &error), "cancel check");
    if (wait_integrity(client, job, 1)) return 1;
    status = eegdb_storage_client_cancel_integrity_check(client, job, &error);
    if (expect_error(status, &error, "released check") != 0) return 1;
    CHECK(eegdb_storage_client_check_integrity_start(client, 0, &job, &error), "restart check");
    if (wait_integrity(client, job, 0)) return 1;
    char *list = NULL;
    CHECK(eegdb_storage_client_research_json(client, "{\"op\":\"list\"}", &list, &error), "fixture list");
    const char *cursor = list, *prefix = "\"snapshot_id\":\"";
    const char *windows = "\"windows\":[{\"study_id\":\"shared\",\"channels\":[0],"
                          "\"idx_start\":4294967300,\"idx_end\":4294967304}]}";
    const unsigned char expected[] = {0, 0, 254, 255, 7, 0};
    char request[512];
    snprintf(request, sizeof(request), "{%s", windows);
    status = eegdb_storage_client_windows(client, request, &json, &data, &bytes, &error);
    if (status != EEGDB_STORAGE_NOT_FOUND || json || data || bytes)
      return fail("deleted live study", error);
    if (expect_error(status, &error, "live read error") != 0) return 1;
    for (int rev = 2; rev >= 1; --rev) {
      char id[64];
      cursor = strstr(cursor, prefix);
      if (!cursor || sscanf(cursor + strlen(prefix), "%63[A-Za-z0-9]", id) != 1)
        return fail("fixture snapshot ID", NULL);
      cursor += strlen(prefix);
      snprintf(request, sizeof(request), "{\"op\":\"manifest\",\"snapshot_id\":\"%s\"}", id);
      CHECK(eegdb_storage_client_research_json(client, request, &json, &error), "fixture manifest");
      if (!strstr(json, "\"split\":\"test\"") || !strstr(json, "\"study_id\":\"shared\"") ||
          !strstr(json, "\"layer_id\":\"events\"") || !strstr(json, "\"start_us\":0") ||
          !strstr(json, rev == 1 ? "\"revision\":1" : "\"revision\":2") ||
          !strstr(json, rev == 1 ? "\"label\":\"First\"" : "\"label\":\"Second\"") ||
          (rev == 1 ? !strstr(json, "\"confidence\":0") : strstr(json, "\"confidence\"") != NULL))
        return fail("frozen labels", NULL);
      eegdb_storage_client_free(json);
      snprintf(request, sizeof(request), "{\"snapshot_id\":\"%s\",\"limit\":3,%s", id, windows);
      status = eegdb_storage_client_windows(client, request, &json, &data, &bytes, &error);
      if (status != EEGDB_STORAGE_LIMIT || json || data || bytes) return fail("window limit", error);
      if (expect_error(status, &error, "limit error") != 0) return 1;
      snprintf(request, sizeof(request), "{\"snapshot_id\":\"%s\",%s", id, windows);
      CHECK(eegdb_storage_client_windows(client, request, &json, &data, &bytes, &error), "fixture window");
      if (bytes != sizeof(expected) || memcmp(data, expected, bytes) ||
          !strstr(json, "\"channel_id\":0") ||
          !strstr(json, "\"start\":4294967300,\"end\":4294967302") ||
          !strstr(json, "\"start\":4294967303,\"end\":4294967304"))
        return fail("fixture samples", NULL);
      eegdb_storage_client_free(data);
      eegdb_storage_client_free(json);
    }
    eegdb_storage_client_free(list);
    CHECK(eegdb_storage_client_close(&client, &error), "fixture close");
    return 0;
  }
  if (argc != 2) {
    fprintf(stderr, "usage: %s DATABASE_DIRECTORY\n", argv[0]);
    return 2;
  }
  char shared_path[4096], catalog_path[4096];
  int shared_len = snprintf(shared_path, sizeof(shared_path), "%s-shared", argv[1]);
  int catalog_len = snprintf(catalog_path, sizeof(catalog_path), "%s-catalog", argv[1]);
  if (shared_len < 0 || (size_t)shared_len >= sizeof(shared_path) ||
      catalog_len < 0 || (size_t)catalog_len >= sizeof(catalog_path))
    return fail("shared catalog path too long", NULL);
  CHECK(eegdb_storage_client_open_with_catalog(shared_path, catalog_path, &client, &error),
        "open with catalog");
  CHECK(eegdb_storage_client_research_json(client, "{\"op\":\"identity\"}", &json, &error),
        "shared identity");
  if (json == NULL || strstr(json, "catalog_id") == NULL)
    return fail("shared catalog identity", NULL);
  eegdb_storage_client_free(json);
  json = NULL;
  CHECK(eegdb_storage_client_close(&client, &error), "close shared store");
  status = eegdb_storage_client_list_studies_json(NULL, &json, &error);
  if (expect_error(status, &error, "null client contract") != 0) return 1;
  CHECK(eegdb_storage_client_open(argv[1], &client, &error), "open store");
  for (int i = 0; i < THREADS; ++i) {
    workers[i] = (worker_args){client, 0};
    if (pthread_create(&threads[i], NULL, list_worker, &workers[i]) != 0)
      return fail("start reader thread", NULL);
  }
  for (int i = 0; i < THREADS; ++i) {
    (void)pthread_join(threads[i], NULL);
    if (workers[i].failed) return fail("concurrent list", NULL);
  }

  const char *study =
      "{\"study_id\":\"c-api\",\"name\":\"C API\",\"channels\":["
      "{\"channel_id\":0,\"label\":\"I16\",\"sample_rate\":256,\"data_type\":1},"
      "{\"channel_id\":1,\"label\":\"F32\",\"sample_rate\":256,\"data_type\":3},"
      "{\"channel_id\":2,\"label\":\"I24\",\"sample_rate\":256,\"data_type\":2},"
      "{\"channel_id\":3,\"label\":\"F64\",\"sample_rate\":256,\"data_type\":4},"
      "{\"channel_id\":4,\"label\":\"I64\",\"sample_rate\":256,\"data_type\":5}]}";
  CHECK(eegdb_storage_client_create_study_json(client, study, &error),
        "create study");
  CHECK(eegdb_storage_client_get_study_json(client, "c-api", &json, &error),
        "get study");
  if (strstr(json, "C API") == NULL) return fail("study JSON", NULL);
  eegdb_storage_client_free(json);
  const char *updated =
      "{\"study_id\":\"c-api\",\"name\":\"C API updated\",\"channels\":["
      "{\"channel_id\":0,\"label\":\"I16\",\"sample_rate\":256,\"data_type\":1},"
      "{\"channel_id\":1,\"label\":\"F32\",\"sample_rate\":256,\"data_type\":3},"
      "{\"channel_id\":2,\"label\":\"I24\",\"sample_rate\":256,\"data_type\":2},"
      "{\"channel_id\":3,\"label\":\"F64\",\"sample_rate\":256,\"data_type\":4},"
      "{\"channel_id\":4,\"label\":\"I64\",\"sample_rate\":256,\"data_type\":5}]}";
  CHECK(eegdb_storage_client_update_study_json(client, updated, &error),
        "update study");
  CHECK(eegdb_storage_client_list_studies_json(client, &json, &error),
        "list studies");
  if (strstr(json, "c-api") == NULL) return fail("study list", NULL);
  eegdb_storage_client_free(json);

  CHECK(eegdb_storage_client_write_int16(client, "c-api", 0, 0, a16, 4,
                                          &error),
        "write int16");
  CHECK(eegdb_storage_client_write_float32(client, "c-api", 1, 0, af32, 3,
                                            &error),
        "write float32");
  CHECK(eegdb_storage_client_write_int24(client, "c-api", 2, 0, a24, 3,
                                          &error),
        "write int24");
  CHECK(eegdb_storage_client_write_float64(client, "c-api", 3, 0, af64, 3,
                                            &error),
        "write float64");
  CHECK(eegdb_storage_client_write_int64(client, "c-api", 4, 0, a64, 3,
                                          &error),
        "write int64");
  CHECK(eegdb_storage_client_write_int64(client, "c-api", 4, 3, b64, 2,
                                          &error),
        "append int64");
  CHECK(eegdb_storage_client_read_int16(client, "c-api", 0, 0, 4, &r16,
                                         &count, &error),
        "read int16");
  if (count != 4 || r16[1] != -2) return fail("int16 values", NULL);
  eegdb_storage_client_free(r16);
  CHECK(eegdb_storage_client_read_float32(client, "c-api", 1, 0, 3, &rf32,
                                           &count, &error),
        "read float32");
  if (count != 3 || rf32[1] != -2.25f) return fail("float32 values", NULL);
  eegdb_storage_client_free(rf32);
  CHECK(eegdb_storage_client_read_int24(client, "c-api", 2, 0, 3, &r24,
                                         &count, &error),
        "read int24");
  if (count != 3 || r24[0] != -8388608) return fail("int24 values", NULL);
  eegdb_storage_client_free(r24);
  CHECK(eegdb_storage_client_read_float64(client, "c-api", 3, 0, 3, &rf64,
                                           &count, &error),
        "read float64");
  if (count != 3 || rf64[0] != 1.125) return fail("float64 values", NULL);
  eegdb_storage_client_free(rf64);
  CHECK(eegdb_storage_client_read_int64(client, "c-api", 4, 0, 5, &r64,
                                         &count, &error),
        "read int64");
  if (count != 5 || r64[3] != 12 || r64[4] != 13)
    return fail("int64 values", NULL);
  eegdb_storage_client_free(r64);

  CHECK(eegdb_storage_client_append_events_json(
            client, "c-api",
            "[{\"type\":\"marker\",\"onset_us\":100,\"channel_id\":65535,\"code\":\"c-A\"}]",
            &error),
        "append events");
  CHECK(eegdb_storage_client_query_events_json(
            client, "c-api", "{\"code_prefix\":\"c-\"}", &json, &error),
        "query events");
  if (strstr(json, "c-A") == NULL) return fail("event JSON", NULL);
  eegdb_storage_client_free(json);
  CHECK(eegdb_storage_client_flush(client, "c-api", &error), "flush");

  CHECK(eegdb_storage_client_query_signal_snapshot_json(
            client, "c-api", 0, 3, &json, &error),
        "sync snapshot");
  if (strstr(json, "channels") == NULL) return fail("snapshot JSON", NULL);
  eegdb_storage_client_free(json);
  CHECK(eegdb_storage_client_query_signal_snapshot_start(
            client, "c-api", 0, 3, &job, &error),
        "start snapshot");
  if (wait_snapshot(client, job) != 0) return 1;
  status = eegdb_storage_client_cancel_signal_snapshot(client, UINT64_MAX,
                                                        &error);
  if (expect_error(status, &error, "cancel missing snapshot") != 0) return 1;

  CHECK(eegdb_storage_client_research_json(client,
      "{\"op\":\"link\",\"study_id\":\"c-api\",\"issuer\":\"site\",\"identifier\":\"1\"}",
      &json, &error), "link study");
  if (!strstr(json, "person_id")) return fail("person", NULL);
  eegdb_storage_client_free(json);
  void *packed = NULL;
  size_t bytes = 0;
  CHECK(eegdb_storage_client_windows(client,
      "{\"windows\":[{\"study_id\":\"c-api\",\"channels\":[0],\"idx_start\":0,\"idx_end\":3}]}",
      &json, &packed, &bytes, &error), "packed samples");
  if (bytes != 6 || !strstr(json, "\"byte_offset\":0")) return fail("window", NULL);
  eegdb_storage_client_free(packed);
  eegdb_storage_client_free(json);
  CHECK(eegdb_storage_client_annotations_json(client,
        "{\"op\":\"create_set\",\"study_id\":\"c-api\",\"info\":{\"name\":\"Research\"},\"labels\":[]}",
        &json, &error), "create annotation set");
  if (!strstr(json, "\"revision\":1")) return fail("annotation revision", NULL);
  eegdb_storage_client_free(json);

  CHECK(eegdb_storage_client_add_quality_annotation_json(
            client,
            "{\"study_id\":\"c-api\",\"channel_id\":0,\"start_index\":1,\"end_index\":3,\"type\":\"flatline\",\"severity\":\"bad\",\"confidence\":1,\"source\":\"manual\"}",
            &json, &error),
        "add annotation");
  char *id_key = strstr(json, "\"id\":");
  if (id_key == NULL) return fail("annotation ID", NULL);
  int64_t annotation_id = strtoll(id_key + strlen("\"id\":"), NULL, 10);
  eegdb_storage_client_free(json);
  char annotation[1024];
  (void)snprintf(
      annotation, sizeof(annotation),
      "{\"id\":%lld,\"study_id\":\"c-api\",\"channel_id\":0,\"start_index\":1,\"end_index\":3,\"type\":\"flatline\",\"severity\":\"warning\",\"confidence\":1,\"source\":\"manual\"}",
      (long long)annotation_id);
  CHECK(eegdb_storage_client_update_quality_annotation_json(
            client, annotation, &json, &error),
        "update annotation");
  eegdb_storage_client_free(json);
  CHECK(eegdb_storage_client_query_quality_annotations_json(
            client, "{\"study_id\":\"c-api\"}", &json, &error),
        "query annotations");
  if (strstr(json, "flatline") == NULL) return fail("annotation JSON", NULL);
  eegdb_storage_client_free(json);
  CHECK(eegdb_storage_client_query_quality_overview_json(
            client, "{\"study_id\":\"c-api\"}", &json, &error),
        "quality overview");
  eegdb_storage_client_free(json);
  CHECK(eegdb_storage_client_quality_summaries_json(client, "c-api", &json,
                                                     &error),
        "quality summaries");
  eegdb_storage_client_free(json);
  CHECK(eegdb_storage_client_delete_quality_annotation(
            client, "c-api", annotation_id, &error),
        "delete annotation");

  CHECK(eegdb_storage_client_check_integrity(client, 1, &json, &error),
        "sync integrity");
  if (strstr(json, "\"ok\":true") == NULL) return fail("integrity JSON", NULL);
  eegdb_storage_client_free(json);
  CHECK(eegdb_storage_client_check_integrity_start(client, 0, &job, &error),
        "start integrity");
  if (wait_integrity(client, job, 0) != 0) return 1;
  status = eegdb_storage_client_cancel_integrity_check(client, UINT64_MAX,
                                                        &error);
  if (expect_error(status, &error, "cancel missing integrity") != 0) return 1;


  if (test_edb_reader(argv[1]) != 0)
    return 1;
  CHECK(eegdb_storage_client_delete_study(client, "c-api", &error),
        "delete study");
  CHECK(eegdb_storage_client_close(&client, &error), "close store");
  if (client != NULL) return fail("close did not clear client", NULL);
  CHECK(eegdb_storage_client_close(&client, &error), "idempotent close");
  puts("C SDK all-public-API checks passed");
  return 0;
}
