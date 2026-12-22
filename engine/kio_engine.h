#ifndef KIO_ENGINE_H
#define KIO_ENGINE_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* Explicit status codes returned across the C ABI boundary. */
#define KIO_OK               0
#define KIO_ERR_NOT_FOUND    1
#define KIO_ERR_INVALID_PATH 2
#define KIO_ERR_IO           3
#define KIO_ERR_PANIC        4

/* Object metadata populated by put/get/head operations. */
typedef struct KioObjectMeta {
    uint64_t size;
    int64_t modified_unix;
    char etag[33];
    char sha256[65];
} KioObjectMeta;

/* Heap buffer allocated by Rust and released via kio_free_buffer. */
typedef struct KioBuffer {
    uint8_t *data;
    size_t len;
    size_t cap;
} KioBuffer;

int32_t kio_put_object(
    const char *data_dir,
    const char *bucket,
    const char *key,
    const uint8_t *data,
    size_t data_len,
    KioObjectMeta *out_meta
);

int32_t kio_get_object(
    const char *data_dir,
    const char *bucket,
    const char *key,
    KioBuffer *out_buf,
    KioObjectMeta *out_meta
);

int32_t kio_head_object(
    const char *data_dir,
    const char *bucket,
    const char *key,
    KioObjectMeta *out_meta
);

int32_t kio_delete_object(
    const char *data_dir,
    const char *bucket,
    const char *key
);

/*
 * Lists objects in a bucket and writes a UTF-8 JSON payload into out_json_buf.
 * prefix, delimiter, continuation_token, and start_after may be NULL (treated as "").
 * max_keys == 0 defaults to 1000.
 * The caller must release out_json_buf with kio_free_buffer.
 */
int32_t kio_list_objects(
    const char *data_dir,
    const char *bucket,
    const char *prefix,
    const char *delimiter,
    uint32_t max_keys,
    const char *continuation_token,
    const char *start_after,
    KioBuffer *out_json_buf
);

void kio_free_buffer(KioBuffer buf);

#ifdef __cplusplus
}
#endif

#endif /* KIO_ENGINE_H */
