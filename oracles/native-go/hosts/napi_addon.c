#define NAPI_VERSION 8
#include <node_api.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include "nf_prefixed.h"

static bool extract_u8_span(napi_env env, napi_value val, uint8_t **ptr_out, size_t *len_out) {
    bool is_ta = false;
    if (napi_is_typedarray(env, val, &is_ta) == napi_ok && is_ta) {
        napi_typedarray_type kind;
        size_t len = 0;
        void *data = NULL;
        napi_value ab = NULL;
        size_t byte_offset = 0;
        if (napi_get_typedarray_info(env, val, &kind, &len, &data, &ab, &byte_offset) != napi_ok) {
            return false;
        }
        if (kind != napi_uint8_array) {
            napi_throw_type_error(env, "ERR_TYPE", "expected Buffer or Uint8Array");
            return false;
        }
        *ptr_out = (uint8_t *)data;
        *len_out = len;
        return true;
    }
    bool is_buf = false;
    if (napi_is_buffer(env, val, &is_buf) == napi_ok && is_buf) {
        void *data = NULL;
        size_t len = 0;
        if (napi_get_buffer_info(env, val, &data, &len) != napi_ok) {
            return false;
        }
        *ptr_out = (uint8_t *)data;
        *len_out = len;
        return true;
    }
    napi_throw_type_error(env, "ERR_TYPE", "expected Buffer or Uint8Array");
    return false;
}

static napi_value js_checksum(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    if (napi_get_cb_info(env, info, &argc, argv, NULL, NULL) != napi_ok || argc < 1) {
        napi_throw_type_error(env, "ERR_ARGS", "checksum(buf) requires 1 argument");
        return NULL;
    }
    uint8_t *ptr = NULL;
    size_t len = 0;
    if (!extract_u8_span(env, argv[0], &ptr, &len)) {
        return NULL;
    }
    uint64_t h = nf_checksum(ptr, len);
    int32_t code = hostrt_last_trap_code();
    if (code != 0) {
        napi_throw_error(env, "ERR_BLOOD_TRAP", "blood trap during checksum");
        return NULL;
    }
    napi_value out = NULL;
    napi_create_bigint_uint64(env, h, &out);
    return out;
}

static napi_value js_xor_inplace(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2];
    if (napi_get_cb_info(env, info, &argc, argv, NULL, NULL) != napi_ok || argc < 2) {
        napi_throw_type_error(env, "ERR_ARGS", "xorInplace(buf, key) requires 2 arguments");
        return NULL;
    }
    uint8_t *ptr = NULL;
    size_t len = 0;
    if (!extract_u8_span(env, argv[0], &ptr, &len)) {
        return NULL;
    }
    uint32_t key = 0;
    if (napi_get_value_uint32(env, argv[1], &key) != napi_ok) {
        napi_throw_type_error(env, "ERR_ARGS", "key must be uint32");
        return NULL;
    }
    uint64_t h = nf_xor_inplace(ptr, len, (uint8_t)(key & 0xffu));
    int32_t code = hostrt_last_trap_code();
    if (code != 0) {
        napi_throw_error(env, "ERR_BLOOD_TRAP", "blood trap during xorInplace");
        return NULL;
    }
    napi_value out = NULL;
    napi_create_bigint_uint64(env, h, &out);
    return out;
}

static napi_value js_div(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2];
    if (napi_get_cb_info(env, info, &argc, argv, NULL, NULL) != napi_ok || argc < 2) {
        napi_throw_type_error(env, "ERR_ARGS", "div(a, b) requires 2 arguments");
        return NULL;
    }
    int64_t a = 0, b = 0;
    if (napi_get_value_int64(env, argv[0], &a) != napi_ok ||
        napi_get_value_int64(env, argv[1], &b) != napi_ok) {
        napi_throw_type_error(env, "ERR_ARGS", "a and b must be integers");
        return NULL;
    }
    int64_t res = nf_div(a, b);
    int32_t code = hostrt_last_trap_code();
    if (code != 0) {
        napi_throw_error(env, "ERR_BLOOD_TRAP", "blood trap during div");
        return NULL;
    }
    napi_value out = NULL;
    napi_create_int64(env, res, &out);
    return out;
}

typedef struct {
    napi_async_work work;
    napi_deferred deferred;
    uint8_t *copy;
    size_t len;
    uint64_t result;
    int32_t trap_code;
} async_checksum_job;

static void async_exec(napi_env env, void *data) {
    (void)env;
    async_checksum_job *job = (async_checksum_job *)data;
    job->result = nf_checksum(job->copy, job->len);
    job->trap_code = hostrt_last_trap_code();
}

static void async_complete(napi_env env, napi_status status, void *data) {
    async_checksum_job *job = (async_checksum_job *)data;
    if (status != napi_ok || job->trap_code != 0) {
        napi_value msg = NULL, err = NULL;
        napi_create_string_utf8(env, "async blood checksum failed", NAPI_AUTO_LENGTH, &msg);
        napi_create_error(env, NULL, msg, &err);
        napi_reject_deferred(env, job->deferred, err);
    } else {
        napi_value out = NULL;
        napi_create_bigint_uint64(env, job->result, &out);
        napi_resolve_deferred(env, job->deferred, out);
    }
    napi_delete_async_work(env, job->work);
    free(job->copy);
    free(job);
}

static napi_value js_checksum_async(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    if (napi_get_cb_info(env, info, &argc, argv, NULL, NULL) != napi_ok || argc < 1) {
        napi_throw_type_error(env, "ERR_ARGS", "checksumAsync(buf) requires 1 argument");
        return NULL;
    }
    uint8_t *ptr = NULL;
    size_t len = 0;
    if (!extract_u8_span(env, argv[0], &ptr, &len)) {
        return NULL;
    }
    async_checksum_job *job = (async_checksum_job *)calloc(1, sizeof(async_checksum_job));
    if (!job) {
        napi_throw_error(env, "ERR_OOM", "allocation failed");
        return NULL;
    }
    if (len > 0) {
        job->copy = (uint8_t *)malloc(len);
        if (!job->copy) {
            free(job);
            napi_throw_error(env, "ERR_OOM", "snapshot allocation failed");
            return NULL;
        }
        memcpy(job->copy, ptr, len);
    }
    job->len = len;

    napi_value promise = NULL;
    if (napi_create_promise(env, &job->deferred, &promise) != napi_ok) {
        free(job->copy);
        free(job);
        return NULL;
    }
    napi_value name = NULL;
    napi_create_string_utf8(env, "nf_checksum_async", NAPI_AUTO_LENGTH, &name);
    if (napi_create_async_work(env, NULL, name, async_exec, async_complete, job, &job->work) != napi_ok) {
        free(job->copy);
        free(job);
        napi_throw_error(env, "ERR_ASYNC", "failed to create async work");
        return NULL;
    }
    if (napi_queue_async_work(env, job->work) != napi_ok) {
        napi_delete_async_work(env, job->work);
        free(job->copy);
        free(job);
        napi_throw_error(env, "ERR_ASYNC", "failed to queue async work");
        return NULL;
    }
    return promise;
}

static napi_value init_addon(napi_env env, napi_value exports) {
    napi_property_descriptor props[] = {
        {"checksum", NULL, js_checksum, NULL, NULL, NULL, napi_default, NULL},
        {"xorInplace", NULL, js_xor_inplace, NULL, NULL, NULL, napi_default, NULL},
        {"div", NULL, js_div, NULL, NULL, NULL, napi_default, NULL},
        {"checksumAsync", NULL, js_checksum_async, NULL, NULL, NULL, napi_default, NULL},
    };
    napi_define_properties(env, exports, sizeof(props) / sizeof(props[0]), props);
    return exports;
}

NAPI_MODULE(NODE_GYP_MODULE_NAME, init_addon)
