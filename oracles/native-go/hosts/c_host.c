#define _GNU_SOURCE
#include <dlfcn.h>
#include <inttypes.h>
#include <malloc.h>
#include <pthread.h>
#include <signal.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/prctl.h>
#include <sys/wait.h>
#include <unistd.h>

#include "nf.h"

static uint64_t glibc_inuse_bytes(void) {
#if defined(__GLIBC__) && (__GLIBC__ > 2 || (__GLIBC__ == 2 && __GLIBC_MINOR__ >= 33))
    struct mallinfo2 mi = mallinfo2();
    return (uint64_t)mi.uordblks + (uint64_t)mi.hblkhd;
#else
    struct mallinfo mi = mallinfo();
    return (uint64_t)(unsigned int)mi.uordblks + (uint64_t)(unsigned int)mi.hblkhd;
#endif
}

static int run_zero_copy(void) {
    uint64_t empty_null = nf_checksum(NULL, 0);
    int32_t c0 = blood_last_trap_code();
    uint8_t dummy = 0;
    uint64_t empty_ptr = nf_checksum(&dummy, 0);
    int32_t c1 = blood_last_trap_code();

    const uint8_t nul_vec[] = { 'a', 0x00, 'b', 0x00, 'c', 0xff };
    uint64_t nul_sum = nf_checksum(nul_vec, sizeof(nul_vec));
    int32_t c2 = blood_last_trap_code();

    uint8_t guarded[16];
    memset(guarded, 0xEE, sizeof(guarded));
    guarded[0] = 0xAA;
    guarded[1] = 0xBB;
    const uint8_t payload[8] = { 0x10, 0x21, 0x32, 0x43, 0x54, 0x65, 0x76, 0x87 };
    memcpy(guarded + 2, payload, 8);
    guarded[10] = 0xCC;
    guarded[11] = 0xDD;

    uint64_t offset_sum = nf_checksum(guarded + 2, 8);
    uint64_t xor_ret = nf_xor_inplace(guarded + 2, 8, 0x5A);
    int32_t c3 = blood_last_trap_code();
    int guards_ok = (guarded[0] == 0xAA && guarded[1] == 0xBB && guarded[10] == 0xCC && guarded[11] == 0xDD);
    int inplace_ok = 1;
    for (size_t i = 0; i < 8; i++) {
        if (guarded[2 + i] != (uint8_t)(payload[i] ^ 0x5A)) {
            inplace_ok = 0;
        }
    }
    uint64_t after_sum = nf_checksum(guarded + 2, 8);

    uint8_t dst[8];
    memset(dst, 0x33, sizeof(dst));
    int32_t st_rc = nf_status(payload, 8, dst, 8);
    int32_t c4 = blood_last_trap_code();
    int inv_ok = (st_rc == 0);
    for (size_t i = 0; i < 8; i++) {
        if (dst[i] != (uint8_t)(payload[i] ^ 0xFF)) {
            inv_ok = 0;
        }
    }

    printf("{\"empty_null\":\"%" PRIx64 "\",\"empty_ptr\":\"%" PRIx64 "\",\"nul_sum\":\"%" PRIx64
           "\",\"offset_sum\":\"%" PRIx64 "\",\"xor_ret\":\"%" PRIx64 "\",\"after_sum\":\"%" PRIx64
           "\",\"guards_ok\":%d,\"inplace_ok\":%d,\"inv_ok\":%d,\"codes_ok\":%d}\n",
           empty_null, empty_ptr, nul_sum, offset_sum, xor_ret, after_sum,
           guards_ok, inplace_ok, inv_ok,
           (c0 == 0 && c1 == 0 && c2 == 0 && c3 == 0 && c4 == 0) ? 1 : 0);
    return 0;
}

static int run_traps(void) {
    const uint8_t src[4] = { 1, 2, 3, 4 };
    uint8_t dst_ok[4] = { 0, 0, 0, 0 };
    int32_t ok_rc = nf_status(src, 4, dst_ok, 4);
    int32_t ok_code = blood_last_trap_code();

    uint8_t dst_short[2] = { 0x77, 0x88 };
    int32_t short_rc = nf_status(src, 4, dst_short, 2);
    int32_t short_code = blood_last_trap_code();
    const char *short_msg = blood_last_trap_msg();
    int short_untouched = (dst_short[0] == 0x77 && dst_short[1] == 0x88);

    uint8_t alias_buf[4] = { 0x11, 0x22, 0x33, 0x44 };
    int32_t alias_rc = nf_status(alias_buf, 4, alias_buf, 4);
    int32_t alias_code = blood_last_trap_code();
    int alias_untouched = (alias_buf[0] == 0x11 && alias_buf[1] == 0x22 &&
                           alias_buf[2] == 0x33 && alias_buf[3] == 0x44);

    uint64_t null_rc = nf_checksum(NULL, 4);
    int32_t null_code = blood_last_trap_code();

    int64_t div_rc = nf_div(100, 0);
    int32_t div_code = blood_last_trap_code();
    const char *div_msg = blood_last_trap_msg();
    int div_msg_nonempty = (div_msg != NULL && div_msg[0] != '\0');

    int64_t rec_rc = nf_div(84, 7);
    int32_t rec_code = blood_last_trap_code();

    const uint8_t par_data[8] = { 1, 2, 3, 4, 5, 6, 7, 8 };
    uint64_t par_ok = nf_par_checksum(par_data, 8, 0);
    int32_t par_ok_code = blood_last_trap_code();
    uint64_t par_trap_rc = nf_par_checksum(par_data, 8, 2);
    int32_t par_trap_code = blood_last_trap_code();
    int64_t post_par_rc = nf_div(42, 6);
    int32_t post_par_code = blood_last_trap_code();

    printf("{\"ok_rc\":%d,\"ok_code\":%d,\"short_rc\":%d,\"short_code\":%d,\"short_msg\":%d,"
           "\"short_untouched\":%d,\"alias_rc\":%d,\"alias_code\":%d,\"alias_untouched\":%d,"
           "\"null_rc\":%" PRIu64 ",\"null_code\":%d,\"div_rc\":%" PRId64 ",\"div_code\":%d,"
           "\"div_msg\":%d,\"rec_rc\":%" PRId64 ",\"rec_code\":%d,\"par_ok_hex\":\"%" PRIx64 "\","
           "\"par_ok_code\":%d,\"par_trap_rc\":%" PRIu64 ",\"par_trap_code\":%d,"
           "\"post_par_rc\":%" PRId64 ",\"post_par_code\":%d}\n",
           ok_rc, ok_code, short_rc, short_code, (short_msg && short_msg[0] != '\0') ? 1 : 0,
           short_untouched, alias_rc, alias_code, alias_untouched,
           null_rc, null_code, div_rc, div_code, div_msg_nonempty,
           rec_rc, rec_code, par_ok, par_ok_code,
           par_trap_rc, par_trap_code, post_par_rc, post_par_code);
    return 0;
}

typedef struct {
    int tid;
    pthread_barrier_t *bar;
    _Atomic int *errors;
    uint64_t xor_sum;
} thread_arg_t;

static void *thread_worker(void *vp) {
    thread_arg_t *arg = (thread_arg_t *)vp;
    if (blood_thread_enter() != 0) {
        atomic_fetch_add(arg->errors, 1);
    }
    uint8_t buf[8];
    for (int i = 0; i < 8; i++) {
        buf[i] = (uint8_t)(arg->tid * 17 + i);
    }
    uint64_t acc = 0;
    // Odd iteration count (121) ensures XOR does not cancel out a constant wrong digest,
    // and reading blood_last_trap_code AFTER the barrier proves peer clean/trap calls do not clobber TLS state.
    for (int r = 0; r < 121; r++) {
        if ((arg->tid & 1) == 0) {
            uint64_t h = nf_checksum(buf, 8);
            int64_t q = nf_div(100, 5);
            pthread_barrier_wait(arg->bar);
            int32_t c2 = blood_last_trap_code();
            if (c2 != 0 || q != 20) {
                atomic_fetch_add(arg->errors, 1);
            }
            pthread_barrier_wait(arg->bar);
            acc ^= h;
        } else {
            int64_t z = nf_div(100, 0);
            pthread_barrier_wait(arg->bar);
            int32_t ct = blood_last_trap_code();
            if (z != 0 || ct != 2) {
                atomic_fetch_add(arg->errors, 1);
            }
            int64_t ok = nf_div(25, 5);
            int32_t cok = blood_last_trap_code();
            pthread_barrier_wait(arg->bar);
            if (ok != 5 || cok != 0) {
                atomic_fetch_add(arg->errors, 1);
            }
            acc ^= nf_checksum(buf, 8);
        }
    }
    arg->xor_sum = acc;
    blood_thread_leave();
    return NULL;
}

static int run_threads(void) {
    enum { N = 8 };
    pthread_t th[N];
    thread_arg_t args[N];
    pthread_barrier_t bar;
    _Atomic int errors = 0;
    pthread_barrier_init(&bar, NULL, N);
    for (int i = 0; i < N; i++) {
        args[i].tid = i;
        args[i].bar = &bar;
        args[i].errors = &errors;
        args[i].xor_sum = 0;
        if (pthread_create(&th[i], NULL, thread_worker, &args[i]) != 0) {
            return 2;
        }
    }
    uint64_t total = 0;
    for (int i = 0; i < N; i++) {
        pthread_join(th[i], NULL);
        total ^= args[i].xor_sum;
    }
    pthread_barrier_destroy(&bar);
    printf("{\"threads\":%d,\"errors\":%d,\"xor_sum\":\"%" PRIx64 "\"}\n",
           N, atomic_load(&errors), total);
    return 0;
}

static int run_fork(const char *hold_ms_str) {
    int hold_ms = hold_ms_str ? atoi(hold_ms_str) : 0;
    const uint8_t msg[8] = { 'f', 'o', 'r', 'k', 't', 'e', 's', 't' };
    uint64_t pre = nf_checksum(msg, 8);
    uint64_t par = nf_par_checksum(msg, 8, 0);
    if (par == 0) {
        return 3;
    }

    int pfd[2];
    if (pipe(pfd) != 0) {
        return 4;
    }
    pid_t parent_pid = getpid();
    pid_t pid = fork();
    if (pid < 0) {
        return 5;
    }
    if (pid == 0) {
        prctl(PR_SET_PDEATHSIG, SIGKILL);
        if (getppid() != parent_pid) {
            _exit(99);
        }
        alarm(5);
        close(pfd[0]);
        if (hold_ms > 0) {
            char ready[32];
            int rn = snprintf(ready, sizeof(ready), "CHILD_READY %d\n", (int)getpid());
            if (rn > 0) {
                (void)!write(STDOUT_FILENO, ready, (size_t)rn);
            }
            usleep((useconds_t)hold_ms * 1000u);
        }
        uint8_t child_buf[8];
        memcpy(child_buf, msg, 8);
        uint64_t csum = nf_checksum(child_buf, 8);
        uint64_t cxor = nf_xor_inplace(child_buf, 8, 0x3C);
        int32_t ccode = blood_last_trap_code();
        uint64_t out[3] = { csum, cxor, (uint64_t)(uint32_t)ccode };
        (void)!write(pfd[1], out, sizeof(out));
        close(pfd[1]);
        _exit(0);
    }
    close(pfd[1]);
    uint64_t out[3] = { 0, 0, 999 };
    ssize_t n = read(pfd[0], out, sizeof(out));
    close(pfd[0]);
    int st = 0;
    waitpid(pid, &st, 0);
    uint64_t post = nf_checksum(msg, 8);
    int32_t post_code = blood_last_trap_code();

    printf("{\"pre\":\"%" PRIx64 "\",\"child_sum\":\"%" PRIx64 "\",\"child_xor\":\"%" PRIx64
           "\",\"child_code\":%" PRIu64 ",\"child_read\":%zd,\"child_ok\":%d,"
           "\"post\":\"%" PRIx64 "\",\"post_code\":%d}\n",
           pre, out[0], out[1], out[2], n,
           (WIFEXITED(st) && WEXITSTATUS(st) == 0) ? 1 : 0, post, post_code);
    return 0;
}

typedef uint64_t (*alloc_fn_t)(uint64_t, int64_t);
typedef int32_t (*trap_code_fn_t)(void);

static volatile uint8_t g_sink = 0;

static int run_alloc_leak(const char *mode, const char *cdylib_path) {
    alloc_fn_t alloc_fn = nf_alloc_trap;
    trap_code_fn_t code_fn = blood_last_trap_code;
    void *dl = NULL;
    if (strcmp(mode, "cdylib") == 0) {
        if (!cdylib_path) return 2;
        dl = dlopen(cdylib_path, RTLD_NOW | RTLD_LOCAL);
        if (!dl) return 3;
        alloc_fn = (alloc_fn_t)dlsym(dl, "nf_alloc_trap");
        code_fn = (trap_code_fn_t)dlsym(dl, "blood_last_trap_code");
        if (!alloc_fn || !code_fn) return 4;
    }

    const uint64_t alloc_size = 65536;
    const int warm_iters = 8;
    const int iters = 32;
    const int ctrl_n = 16;

    uint64_t expected_ok = 0;
    for (int i = 0; i < warm_iters; i++) {
        expected_ok = alloc_fn(alloc_size, 4);
        if (code_fn() != 0) return 5;
    }

    // Positive control: deliberate C heap retention proves allocator meter detects leaks.
    void *held[16];
    uint64_t ctrl_b0 = glibc_inuse_bytes();
    for (int i = 0; i < ctrl_n; i++) {
        uint8_t *p = (uint8_t *)malloc(alloc_size);
        if (!p) return 6;
        p[0] = (uint8_t)i;
        p[alloc_size - 1] = (uint8_t)(i ^ 0x55);
        g_sink ^= p[0] ^ p[alloc_size - 1];
        held[i] = p;
    }
    uint64_t ctrl_b1 = glibc_inuse_bytes();
    for (int i = 0; i < ctrl_n; i++) {
        free(held[i]);
    }
    uint64_t ctrl_b2 = glibc_inuse_bytes();
    int64_t ctrl_retained_per = ((int64_t)ctrl_b1 - (int64_t)ctrl_b0) / ctrl_n;
    int64_t ctrl_after_free = (int64_t)ctrl_b2 - (int64_t)ctrl_b0;

    // Normal batch control: non-trapping Blood calls.
    uint64_t norm_b0 = glibc_inuse_bytes();
    int norm_ok = 1;
    for (int i = 0; i < iters; i++) {
        uint64_t v = alloc_fn(alloc_size, 4);
        if (code_fn() != 0 || v != expected_ok) norm_ok = 0;
    }
    uint64_t norm_b1 = glibc_inuse_bytes();
    int64_t norm_per = ((int64_t)norm_b1 - (int64_t)norm_b0) / iters;

    // Trapped batch: every call allocates and touches alloc_size, then divides by 0.
    uint64_t trap_b0 = glibc_inuse_bytes();
    int trap_codes_ok = 1;
    for (int i = 0; i < iters; i++) {
        uint64_t v = alloc_fn(alloc_size, 0);
        if (v != 0 || code_fn() != 2) trap_codes_ok = 0;
    }
    uint64_t trap_b1 = glibc_inuse_bytes();
    int64_t trap_per = ((int64_t)trap_b1 - (int64_t)trap_b0) / iters;

    // Recovery after trapped batch.
    uint64_t rec_v = alloc_fn(alloc_size, 4);
    int rec_ok = (code_fn() == 0 && rec_v == expected_ok);

    printf("{\"mode\":\"%s\",\"alloc_size\":%" PRIu64 ",\"iters\":%d,"
           "\"ctrl_retained_per\":%" PRId64 ",\"ctrl_after_free\":%" PRId64 ","
           "\"norm_ok\":%d,\"norm_per\":%" PRId64 ",\"trap_codes_ok\":%d,"
           "\"trap_per\":%" PRId64 ",\"rec_ok\":%d}\n",
           mode, alloc_size, iters, ctrl_retained_per, ctrl_after_free,
           norm_ok, norm_per, trap_codes_ok, trap_per, rec_ok);
    if (dl) dlclose(dl);
    return 0;
}

typedef uint64_t (*plugin_alloc_fn_t)(uint64_t, int64_t, int32_t *);
typedef uint64_t (*plugin_ck_fn_t)(const uint8_t *, size_t);
typedef int32_t (*plugin_trap_fn_t)(int64_t, int64_t, int64_t *);

typedef struct {
    int is_cdylib;
    plugin_alloc_fn_t p_alloc;
    alloc_fn_t c_alloc;
    pthread_mutex_t mu;
    pthread_cond_t cv_called;
    pthread_cond_t cv_release;
    int called;
    int release;
    int ok;
} dlclose_sync_t;

static void *dlclose_worker(void *vp) {
    dlclose_sync_t *s = (dlclose_sync_t *)vp;
    if (s->is_cdylib) {
        uint64_t v = s->c_alloc(4096, 4);
        s->ok = (v != 0);
    } else {
        int32_t code = -1;
        uint64_t v = s->p_alloc(4096, 4, &code);
        s->ok = (v != 0 && code == 0);
    }
    pthread_mutex_lock(&s->mu);
    s->called = 1;
    pthread_cond_signal(&s->cv_called);
    while (!s->release) {
        pthread_cond_wait(&s->cv_release, &s->mu);
    }
    pthread_mutex_unlock(&s->mu);
    return NULL;
}

static int run_dlclose_joined(const char *so_path, const char *kind) {
    int is_cdylib = (strcmp(kind, "cdylib") == 0);
    for (int i = 0; i < 5; i++) {
        void *h = dlopen(so_path, RTLD_NOW | RTLD_LOCAL);
        if (!h) return 2;
        dlclose_sync_t s;
        memset(&s, 0, sizeof(s));
        s.is_cdylib = is_cdylib;
        s.release = 1;
        pthread_mutex_init(&s.mu, NULL);
        pthread_cond_init(&s.cv_called, NULL);
        pthread_cond_init(&s.cv_release, NULL);
        if (is_cdylib) {
            s.c_alloc = (alloc_fn_t)dlsym(h, "nf_alloc_trap");
            if (!s.c_alloc) return 3;
        } else {
            s.p_alloc = (plugin_alloc_fn_t)dlsym(h, "plugin_alloc");
            if (!s.p_alloc) return 3;
        }
        pthread_t th;
        if (pthread_create(&th, NULL, dlclose_worker, &s) != 0) return 4;
        pthread_join(th, NULL);
        pthread_mutex_destroy(&s.mu);
        pthread_cond_destroy(&s.cv_called);
        pthread_cond_destroy(&s.cv_release);
        if (!s.ok) return 5;
        if (dlclose(h) != 0) return 6;
    }
    printf("{\"cycles\":5,\"joined_ok\":1}\n");
    return 0;
}

static int run_dlclose_live_thread(const char *so_path, const char *kind) {
    int is_cdylib = (strcmp(kind, "cdylib") == 0);
    void *h = dlopen(so_path, RTLD_NOW | RTLD_LOCAL);
    if (!h) return 2;
    dlclose_sync_t s;
    memset(&s, 0, sizeof(s));
    s.is_cdylib = is_cdylib;
    pthread_mutex_init(&s.mu, NULL);
    pthread_cond_init(&s.cv_called, NULL);
    pthread_cond_init(&s.cv_release, NULL);
    if (is_cdylib) {
        s.c_alloc = (alloc_fn_t)dlsym(h, "nf_alloc_trap");
        if (!s.c_alloc) return 3;
    } else {
        s.p_alloc = (plugin_alloc_fn_t)dlsym(h, "plugin_alloc");
        if (!s.p_alloc) return 3;
    }
    pthread_t th;
    if (pthread_create(&th, NULL, dlclose_worker, &s) != 0) return 4;

    pthread_mutex_lock(&s.mu);
    while (!s.called) {
        pthread_cond_wait(&s.cv_called, &s.mu);
    }
    pthread_mutex_unlock(&s.mu);
    if (!s.ok) return 5;

    int rc = dlclose(h);
    // Flush marker BEFORE allowing worker thread to exit (so SIGSEGV during TLS teardown is unambiguous).
    printf("DLCLOSE_DONE %d\n", rc == 0 ? 1 : 0);
    fflush(stdout);

    pthread_mutex_lock(&s.mu);
    s.release = 1;
    pthread_cond_signal(&s.cv_release);
    pthread_mutex_unlock(&s.mu);

    pthread_join(th, NULL);
    pthread_mutex_destroy(&s.mu);
    pthread_cond_destroy(&s.cv_called);
    pthread_cond_destroy(&s.cv_release);

    printf("{\"dlclose_ok\":%d,\"worker_exited\":1}\n", rc == 0 ? 1 : 0);
    fflush(stdout);
    return 0;
}

static int run_coexist(const char *plugin_path) {
    void *ssl = dlopen("libssl.so.3", RTLD_NOW | RTLD_GLOBAL);
    if (!ssl) ssl = dlopen("libssl.so.1.1", RTLD_NOW | RTLD_GLOBAL);
    void *sq = dlopen("libsqlite3.so.0", RTLD_NOW | RTLD_GLOBAL);
    if (!ssl || !sq) {
        printf("{\"libs_found\":0}\n");
        return 0;
    }
    typedef const char *(*openssl_ver_fn)(int);
    typedef const char *(*sqlite_ver_fn)(void);
    openssl_ver_fn ssl_ver = (openssl_ver_fn)dlsym(ssl, "OpenSSL_version");
    sqlite_ver_fn sq_ver = (sqlite_ver_fn)dlsym(sq, "sqlite3_libversion");
    if (!ssl_ver || !sq_ver) return 2;

    const char *s1 = ssl_ver(0);
    const char *q1 = sq_ver();
    if (!s1 || !q1 || s1[0] == '\0' || q1[0] == '\0') return 3;
    char s1_copy[128], q1_copy[128];
    snprintf(s1_copy, sizeof(s1_copy), "%s", s1);
    snprintf(q1_copy, sizeof(q1_copy), "%s", q1);

    void *pl = dlopen(plugin_path, RTLD_NOW | RTLD_LOCAL);
    if (!pl) return 4;
    plugin_ck_fn_t p_ck = (plugin_ck_fn_t)dlsym(pl, "plugin_checksum");
    plugin_trap_fn_t p_trap = (plugin_trap_fn_t)dlsym(pl, "plugin_trap_probe");
    if (!p_ck || !p_trap) return 5;

    const uint8_t sample[6] = { 'f', 'o', 'o', 'b', 'a', 'r' };
    uint64_t h = p_ck(sample, 6);
    int64_t out_v = -1;
    int32_t tcode = p_trap(10, 0, &out_v);
    int32_t okcode = p_trap(42, 7, &out_v);

    const char *s2 = ssl_ver(0);
    const char *q2 = sq_ver();
    int ver_match = (s2 && q2 && strcmp(s1_copy, s2) == 0 && strcmp(q1_copy, q2) == 0);

    printf("{\"libs_found\":1,\"ver_match\":%d,\"checksum\":\"%" PRIx64
           "\",\"trap_code\":%d,\"ok_code\":%d,\"ok_val\":%" PRId64 "}\n",
           ver_match, h, tcode, okcode, out_v);
    return 0;
}

static int run_profiler(const char *prof_path, const char *lib_path) {
    if (!prof_path || !lib_path) return 2;
    void *lib = dlopen(lib_path, RTLD_NOW | RTLD_GLOBAL);
    if (!lib) {
        printf("{\"loaded\":0}\n");
        return 0;
    }
    typedef int (*start_fn_t)(const char *);
    typedef void (*stop_fn_t)(void);
    start_fn_t start_fn = (start_fn_t)dlsym(lib, "ProfilerStart");
    stop_fn_t stop_fn = (stop_fn_t)dlsym(lib, "ProfilerStop");
    if (!start_fn || !stop_fn) {
        printf("{\"loaded\":1,\"symbols\":0}\n");
        return 0;
    }
    uint8_t buf[2048];
    for (size_t i = 0; i < sizeof(buf); i++) {
        buf[i] = (uint8_t)((i * 13 + 5) & 0xff);
    }
    int started = start_fn(prof_path);
    uint64_t sum = 0;
    if (started) {
        sum = nf_spin(buf, sizeof(buf), 180000);
        stop_fn();
    }
    printf("{\"loaded\":1,\"symbols\":1,\"started\":%d,\"checksum\":\"%" PRIx64 "\"}\n",
           started ? 1 : 0, sum);
    return 0;
}

int main(int argc, char **argv) {
    if (argc < 2) return 64;
    const char *sc = argv[1];
    if (strcmp(sc, "zero-copy") == 0) return run_zero_copy();
    if (strcmp(sc, "traps") == 0) return run_traps();
    if (strcmp(sc, "threads") == 0) return run_threads();
    if (strcmp(sc, "fork") == 0) return run_fork(argc >= 3 ? argv[2] : NULL);
    if (strcmp(sc, "alloc-leak") == 0) return run_alloc_leak(argc >= 3 ? argv[2] : "static", argc >= 4 ? argv[3] : NULL);
    if (strcmp(sc, "dlclose-joined") == 0) return run_dlclose_joined(argc >= 3 ? argv[2] : "", argc >= 4 ? argv[3] : "plugin");
    if (strcmp(sc, "dlclose-live-thread") == 0) return run_dlclose_live_thread(argc >= 3 ? argv[2] : "", argc >= 4 ? argv[3] : "plugin");
    if (strcmp(sc, "coexist") == 0) return run_coexist(argc >= 3 ? argv[2] : "");
    if (strcmp(sc, "profiler") == 0) return run_profiler(argc >= 3 ? argv[2] : NULL, argc >= 4 ? argv[3] : NULL);
    return 64;
}
