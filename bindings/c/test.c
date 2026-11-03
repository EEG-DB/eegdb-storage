#define _POSIX_C_SOURCE 200809L
#include "eegdb_storage.h"

#include <dirent.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
  eegdb_storage_client *client;
  int failed;
} worker_args;

static void *list_studies_worker(void *opaque) {
  worker_args *args = (worker_args *)opaque;
  for (int i = 0; i < 20; ++i) {
    char *json = NULL;
    char *error = NULL;
    if (eegdb_storage_client_list_studies_json(args->client, &json, &error) !=
            EEGDB_STORAGE_OK ||
        json == NULL) {
      fprintf(stderr, "concurrent list studies failed: %s\n",
              error != NULL ? error : "missing JSON result");
      args->failed = 1;
      eegdb_storage_client_free(error);
      eegdb_storage_client_free(json);
      return NULL;
    }
    eegdb_storage_client_free(json);
  }
  return NULL;
}

static int fail(const char *message, char *error) {
  fprintf(stderr, "%s: %s\n", message,
          error != NULL ? error : "unexpected result");
  eegdb_storage_client_free(error);
  return 1;
}

static int read_edb_segment(const char *database_path) {
  char directory_path[4096];
  char edb_path[4096];
  DIR *directory;
  struct dirent *entry;
  eegdb_edb_reader *reader = NULL;
  char *error = NULL;
  char *channels = NULL;
  int16_t *values = NULL;
  size_t count = 0;
  int found = 0;

  (void)snprintf(directory_path, sizeof(directory_path), "%s/sstables",
                 database_path);
  directory = opendir(directory_path);
  if (directory == NULL) return fail("open SSTable directory", NULL);
  while ((entry = readdir(directory)) != NULL) {
    size_t length = strlen(entry->d_name);
    if (length > 4 && strcmp(entry->d_name + length - 4, ".edb") == 0) {
      size_t directory_length = strlen(directory_path);
      if (directory_length + 1 + length + 1 > sizeof(edb_path)) continue;
      memcpy(edb_path, directory_path, directory_length);
      edb_path[directory_length] = '/';
      memcpy(edb_path + directory_length + 1, entry->d_name, length + 1);
      found = 1;
      break;
    }
  }
  closedir(directory);
  if (!found) return fail("find EDB segment", NULL);

  if (eegdb_edb_reader_open(edb_path, &reader, &error) != EEGDB_STORAGE_OK)
    return fail("open EDB reader", error);
  if (eegdb_edb_reader_channels_json(reader, &channels, &error) !=
          EEGDB_STORAGE_OK ||
      channels == NULL) {
    eegdb_edb_reader_close(&reader, NULL);
    return fail("read EDB channels", error);
  }
  eegdb_storage_client_free(channels);

  if (eegdb_edb_reader_read_int16(reader, 0, 0, 4, &values, &count, &error) !=
          EEGDB_STORAGE_OK ||
      count != 4 || values == NULL || values[0] != 120 || values[1] != -30 ||
      values[2] != 42 || values[3] != 7) {
    eegdb_storage_client_free(values);
    eegdb_edb_reader_close(&reader, NULL);
    return fail("read EDB samples", error);
  }
  eegdb_storage_client_free(values);
  if (eegdb_edb_reader_close(&reader, &error) != EEGDB_STORAGE_OK)
    return fail("close EDB reader", error);
  if (eegdb_edb_reader_close(&reader, &error) != EEGDB_STORAGE_OK)
    return fail("idempotent EDB close", error);
  return 0;
}

int main(int argc, char **argv) {
  enum { THREADS = 4 };
  pthread_t threads[THREADS];
  worker_args args[THREADS];
  eegdb_storage_client *client = NULL;
  char *error = NULL;
  char *empty_json = NULL;
  int16_t input[] = {120, -30, 42, 7};
  int16_t *empty_values = (int16_t *)1;
  size_t empty_count = 99;
  int status;

  if (argc != 2) {
    fprintf(stderr, "usage: %s DATABASE_DIRECTORY\n", argv[0]);
    return 2;
  }

  status = eegdb_storage_client_list_studies_json(NULL, &empty_json, &error);
  if (status != EEGDB_STORAGE_ERROR || error == NULL)
    return fail("null client error contract", error);
  eegdb_storage_client_free(error);
  error = NULL;

  if (eegdb_storage_client_open(argv[1], &client, &error) != EEGDB_STORAGE_OK)
    return fail("open store", error);
  for (int i = 0; i < THREADS; ++i) {
    args[i].client = client;
    args[i].failed = 0;
    if (pthread_create(&threads[i], NULL, list_studies_worker, &args[i]) != 0)
      return fail("start concurrent reader", NULL);
  }
  for (int i = 0; i < THREADS; ++i) {
    pthread_join(threads[i], NULL);
    if (args[i].failed) return 1;
  }

  if (eegdb_storage_client_create_study_json(
          client,
          "{\"study_id\":\"c-sdk-test\",\"name\":\"C SDK test\","
          "\"channels\":[{\"channel_id\":0,\"label\":\"C3\","
          "\"sample_rate\":256,\"data_type\":1}]}",
          &error) != EEGDB_STORAGE_OK)
    return fail("create study", error);

  if (eegdb_storage_client_read_int16(client, "c-sdk-test", 0, 2, 2,
                                       &empty_values, &empty_count, &error) !=
          EEGDB_STORAGE_OK ||
      empty_values != NULL || empty_count != 0)
    return fail("empty half-open range", error);

  if (eegdb_storage_client_write_int16(client, "c-sdk-test", 0, 0, input, 4,
                                        &error) != EEGDB_STORAGE_OK ||
      eegdb_storage_client_flush(client, "c-sdk-test", &error) !=
          EEGDB_STORAGE_OK)
    return fail("write and flush", error);

  if (eegdb_storage_client_close(&client, &error) != EEGDB_STORAGE_OK ||
      client != NULL)
    return fail("close store", error);
  if (eegdb_storage_client_close(&client, &error) != EEGDB_STORAGE_OK)
    return fail("idempotent store close", error);

  if (read_edb_segment(argv[1]) != 0) return 1;
  puts("C SDK checks passed");
  return 0;
}
