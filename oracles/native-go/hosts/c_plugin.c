#include <stddef.h>
#include <stdint.h>
#include "nf_prefixed.h"

uint64_t plugin_checksum(const uint8_t *ptr, size_t len) {
    return nf_checksum(ptr, len);
}

uint64_t plugin_alloc(uint64_t size, int64_t divisor, int32_t *out_code) {
    uint64_t v = nf_alloc_trap(size, divisor);
    if (out_code) {
        *out_code = hostrt_last_trap_code();
    }
    return v;
}

int32_t plugin_trap_probe(int64_t a, int64_t b, int64_t *out_val) {
    int64_t r = nf_div(a, b);
    if (out_val) {
        *out_val = r;
    }
    return hostrt_last_trap_code();
}
