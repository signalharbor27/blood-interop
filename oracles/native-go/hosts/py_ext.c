#define PY_SSIZE_T_CLEAN
#include <Python.h>
#include <pthread.h>
#include <stdint.h>
#include <string.h>
#include "nf_prefixed.h"

static pthread_mutex_t g_rdv_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t g_rdv_cv = PTHREAD_COND_INITIALIZER;
static int g_rdv_waiting = 0;
static int g_rdv_epoch = 0;

static PyObject *py_checksum(PyObject *self, PyObject *arg) {
    (void)self;
    Py_buffer view;
    if (PyObject_GetBuffer(arg, &view, PyBUF_SIMPLE | PyBUF_C_CONTIGUOUS) != 0) {
        return NULL;
    }
    const uint8_t *ptr = (const uint8_t *)view.buf;
    size_t len = (size_t)view.len;
    uint64_t out = 0;
    int32_t code = 0;
    // Release the GIL only for strictly immutable CPython `bytes` objects; a read-only
    // memoryview over a bytearray can still be mutated through the underlying bytearray.
    if (PyBytes_CheckExact(arg)) {
        Py_BEGIN_ALLOW_THREADS
        out = nf_checksum(ptr, len);
        code = hostrt_last_trap_code();
        Py_END_ALLOW_THREADS
    } else {
        out = nf_checksum(ptr, len);
        code = hostrt_last_trap_code();
    }
    PyBuffer_Release(&view);
    if (code != 0) {
        PyErr_Format(PyExc_RuntimeError, "blood trap code %d", (int)code);
        return NULL;
    }
    return PyLong_FromUnsignedLongLong((unsigned long long)out);
}

static PyObject *py_xor_inplace(PyObject *self, PyObject *args) {
    (void)self;
    PyObject *obj = NULL;
    unsigned int key = 0;
    if (!PyArg_ParseTuple(args, "OI", &obj, &key)) {
        return NULL;
    }
    Py_buffer view;
    if (PyObject_GetBuffer(obj, &view, PyBUF_WRITABLE | PyBUF_C_CONTIGUOUS) != 0) {
        return NULL;
    }
    uint64_t out = nf_xor_inplace((uint8_t *)view.buf, (size_t)view.len, (uint8_t)(key & 0xffu));
    int32_t code = hostrt_last_trap_code();
    PyBuffer_Release(&view);
    if (code != 0) {
        PyErr_Format(PyExc_RuntimeError, "blood trap code %d", (int)code);
        return NULL;
    }
    return PyLong_FromUnsignedLongLong((unsigned long long)out);
}

static PyObject *py_div(PyObject *self, PyObject *args) {
    (void)self;
    long long a = 0, b = 0;
    if (!PyArg_ParseTuple(args, "LL", &a, &b)) {
        return NULL;
    }
    int64_t res = 0;
    int32_t code = 0;
    Py_BEGIN_ALLOW_THREADS
    res = nf_div((int64_t)a, (int64_t)b);
    code = hostrt_last_trap_code();
    Py_END_ALLOW_THREADS
    if (code != 0) {
        PyErr_Format(PyExc_RuntimeError, "blood trap code %d", (int)code);
        return NULL;
    }
    return PyLong_FromLongLong((long long)res);
}

static PyObject *py_gil_rendezvous(PyObject *self, PyObject *arg) {
    (void)self;
    if (!PyBytes_CheckExact(arg)) {
        PyErr_SetString(PyExc_BufferError, "gil_rendezvous requires immutable bytes");
        return NULL;
    }
    Py_buffer view;
    if (PyObject_GetBuffer(arg, &view, PyBUF_SIMPLE | PyBUF_C_CONTIGUOUS) != 0) {
        return NULL;
    }
    const uint8_t *ptr = (const uint8_t *)view.buf;
    size_t len = (size_t)view.len;
    uint64_t out = 0;
    int32_t code = 0;
    int timed_out = 0;

    Py_BEGIN_ALLOW_THREADS
    pthread_mutex_lock(&g_rdv_mu);
    int my_epoch = g_rdv_epoch;
    g_rdv_waiting++;
    if (g_rdv_waiting >= 2) {
        g_rdv_waiting = 0;
        g_rdv_epoch++;
        pthread_cond_broadcast(&g_rdv_cv);
    } else {
        struct timespec ts;
        clock_gettime(CLOCK_REALTIME, &ts);
        ts.tv_sec += 3;
        while (g_rdv_epoch == my_epoch) {
            if (pthread_cond_timedwait(&g_rdv_cv, &g_rdv_mu, &ts) != 0) {
                g_rdv_waiting = 0;
                timed_out = 1;
                break;
            }
        }
    }
    pthread_mutex_unlock(&g_rdv_mu);
    if (!timed_out) {
        out = nf_checksum(ptr, len);
        code = hostrt_last_trap_code();
    }
    Py_END_ALLOW_THREADS

    PyBuffer_Release(&view);
    if (timed_out) {
        PyErr_SetString(PyExc_TimeoutError, "GIL was not released for peer thread");
        return NULL;
    }
    if (code != 0) {
        PyErr_Format(PyExc_RuntimeError, "blood trap code %d", (int)code);
        return NULL;
    }
    return PyLong_FromUnsignedLongLong((unsigned long long)out);
}

static PyMethodDef nf_methods[] = {
    {"checksum", py_checksum, METH_O, "Zero-copy FNV-1a checksum over contiguous buffer."},
    {"xor_inplace", py_xor_inplace, METH_VARARGS, "Zero-copy in-place XOR over writable buffer."},
    {"div", py_div, METH_VARARGS, "Checked division with trap-to-RuntimeError conversion."},
    {"gil_rendezvous", py_gil_rendezvous, METH_O, "Two-thread barrier inside GIL-free native call."},
    {NULL, NULL, 0, NULL}
};

static struct PyModuleDef nf_module = {
    PyModuleDef_HEAD_INIT,
    "_nf_py",
    "Blood native_fixture CPython extension",
    -1,
    nf_methods
};

PyMODINIT_FUNC PyInit__nf_py(void) {
    return PyModule_Create(&nf_module);
}
