// Windows ABI, built as a freestanding COFF object. System functions are
// supplied by Go so the same executable can be linked with CGO_ENABLED=0.
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0a00
#endif
#include <windows.h>
#include <winioctl.h>
#include <winternl.h>
#include <stddef.h>

typedef NTSTATUS(NTAPI *chunk_fn)(HANDLE, HANDLE, HANDLE, PIO_STATUS_BLOCK, ULONG, PLARGE_INTEGER,
                                  PLARGE_INTEGER, void *, void *, ULONG);
typedef NTSTATUS(NTAPI *query_fn)(HANDLE, PIO_STATUS_BLOCK, void *, ULONG, ULONG);
typedef ULONG(NTAPI *error_fn)(NTSTATUS);
struct api {
#define WIN(name) __typeof__(&name) name
    WIN(CreateIoCompletionPort);
    WIN(GetQueuedCompletionStatus);
    WIN(AcquireSRWLockExclusive);
    WIN(ReleaseSRWLockExclusive);
    WIN(SleepConditionVariableSRW);
    WIN(WakeAllConditionVariable);
    WIN(GetProcessHeap);
    WIN(HeapAlloc);
    WIN(HeapFree);
    WIN(GetLastError);
    WIN(GlobalMemoryStatusEx);
    WIN(QueryPerformanceCounter);
    WIN(IsProcessorFeaturePresent);
    WIN(GetProcessAffinityMask);
    WIN(CloseHandle);
    WIN(GetFileInformationByHandleEx);
    WIN(SetFileInformationByHandle);
    WIN(SetFilePointerEx);
    WIN(SetEndOfFile);
    WIN(ReadFile);
    WIN(WriteFile);
    WIN(VirtualAlloc);
    WIN(VirtualFree);
    WIN(DeviceIoControl);
    WIN(GetVolumeInformationByHandleW);
    WIN(CreateEventW);
    WIN(WaitForSingleObject);
    WIN(CancelIoEx);
    WIN(TrySubmitThreadpoolCallback);
    WIN(SetEventWhenCallbackReturns);
#undef WIN
    __typeof__(&NtCreateFile) NtCreateFile;
    NTSTATUS(NTAPI *dos_path)(const WCHAR *, UNICODE_STRING *, WCHAR **, void *);
    void(NTAPI *free_path)(UNICODE_STRING *);
    NTSTATUS(NTAPI *query_ea)(HANDLE, PIO_STATUS_BLOCK, void *, ULONG, BOOLEAN, void *, ULONG, ULONG *,
                              BOOLEAN);
    NTSTATUS(NTAPI *set_ea)(HANDLE, PIO_STATUS_BLOCK, void *, ULONG);
    __typeof__(&NtSetInformationFile) set_info;
    NTSTATUS(NTAPI *write_at)(HANDLE, HANDLE, PIO_APC_ROUTINE, void *, PIO_STATUS_BLOCK, void *, ULONG,
                              PLARGE_INTEGER, ULONG *);
    query_fn query_volume;
    query_fn NtQueryInformationFile;
    error_fn RtlNtStatusToDosError;
    chunk_fn NtCopyFileChunk; // optional before Windows 11 22H2
};

struct progress {
    LONG cancel, method;
    LONGLONG done;
    ULONG retain, batch;
    HANDLE owned;
    ULONG requested, peak, adaptive, settled, request_mib, block_mib, peak_request;
    ULONG independent, pool_peak, ready_peak, read_ops, write_ops;
    LONGLONG zero_bytes;
    ULONG rechecks, switches, pending_bytes_peak;
};
struct transfer {
    const struct api *a;
    struct progress *p;
    HANDLE in, out;
    BYTE *buffer;
    BOOL use_chunk;
};
enum { buffer_size = 1 << 20, chunk_size = 16 << 20 };
static BOOL cancelled(struct transfer *t) {
    return __atomic_load_n(&t->p->cancel, __ATOMIC_ACQUIRE) != 0;
}
static void advance(struct transfer *t, LONGLONG bytes) {
    __atomic_add_fetch(&t->p->done, bytes, __ATOMIC_RELEASE);
}
static DWORD buffer(struct transfer *t) {
    if (!t->buffer)
        t->buffer = t->a->VirtualAlloc(NULL, buffer_size, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
    return t->buffer ? 0 : ERROR_OUTOFMEMORY;
}
static DWORD seek(struct transfer *t, HANDLE h, LONGLONG offset) {
    LARGE_INTEGER at;
    at.QuadPart = offset;
    return t->a->SetFilePointerEx(h, at, NULL, FILE_BEGIN) ? 0 : t->a->GetLastError();
}
static BOOL unavailable(DWORD e) {
    return e == ERROR_INVALID_FUNCTION || e == ERROR_INVALID_PARAMETER || e == ERROR_NOT_SUPPORTED ||
           e == ERROR_NOT_SAME_DEVICE || e == ERROR_CALL_NOT_IMPLEMENTED;
}
static DWORD set_length(struct transfer *t, LONGLONG size) {
    FILE_END_OF_FILE_INFO end;
    end.EndOfFile.QuadPart = size;
    if (t->a->SetFileInformationByHandle(t->out, FileEndOfFileInfo, &end, sizeof(end)))
        return 0;
    DWORD err = t->a->GetLastError();
    if (!unavailable(err) || (err = seek(t, t->out, size)))
        return err;
    return t->a->SetEndOfFile(t->out) ? 0 : t->a->GetLastError();
}
// NtCreateFile records source/destination copy intent on supporting kernels.
// Empty relative names reopen the already locked object for asynchronous I/O.
enum open_mode { synchronous, asynchronous, unbuffered_async };
static DWORD open_copy(const struct api *a, HANDLE *result, const WCHAR *path, HANDLE object, BOOL dest,
                       BOOL dir, enum open_mode mode, DWORD attributes) {
    UNICODE_STRING name = {0};
    NTSTATUS status;
    if (path && (status = a->dos_path(path, &name, NULL, NULL)) < 0)
        return a->RtlNtStatusToDosError(status);
    OBJECT_ATTRIBUTES args;
    InitializeObjectAttributes(&args, &name, OBJ_CASE_INSENSITIVE, object, NULL);
    struct {
        LONGLONG flags;
        void *ea;
        ULONG ea_len;
        void *oplocks;
    } extended = {dest ? 2 : 1, NULL, 0, NULL};
    ULONG options = FILE_OPEN_REPARSE_POINT | FILE_OPEN_FOR_BACKUP_INTENT |
                    (dir ? FILE_DIRECTORY_FILE : FILE_NON_DIRECTORY_FILE) |
                    (mode == synchronous ? FILE_SYNCHRONOUS_IO_NONALERT : 0);
    if (mode == unbuffered_async)
        options |= FILE_NO_INTERMEDIATE_BUFFERING;
    IO_STATUS_BLOCK io;
    ACCESS_MASK access =
        SYNCHRONIZE | GENERIC_READ | (dest ? GENERIC_WRITE : 0) | (dest == 2 ? DELETE : 0);
    ULONG share = FILE_SHARE_READ | (dest ? FILE_SHARE_WRITE : 0) | (dest == 1 ? FILE_SHARE_DELETE : 0);
    ULONG disposition = dest && path ? FILE_CREATE : FILE_OPEN;
    if (a->NtCopyFileChunk) {
        status = a->NtCreateFile(result, access, &args, &io, NULL, attributes, share, disposition,
                                 options | 0x10000000, &extended, sizeof(extended));
    } else {
        status = (NTSTATUS)0xc000000d;
    }
    if (status < 0 && unavailable(a->RtlNtStatusToDosError(status))) {
        status = a->NtCreateFile(result, access, &args, &io, NULL, attributes, share, disposition,
                                 options, NULL, 0);
    }
    if (path)
        a->free_path(&name);
    return status < 0 ? a->RtlNtStatusToDosError(status) : 0;
}

static DWORD buffered_range(struct transfer *t, LONGLONG offset, LONGLONG count, BYTE *buf, DWORD capacity) {
    DWORD err;
    if ((err = seek(t, t->in, offset)) || (err = seek(t, t->out, offset)))
        return err;
    while (count) {
        if (cancelled(t))
            return ERROR_OPERATION_ABORTED;
        DWORD want = (DWORD)(count > capacity ? capacity : count), n;
        if (!t->a->ReadFile(t->in, buf, want, &n, NULL))
            return t->a->GetLastError();
        if (!n)
            return ERROR_HANDLE_EOF;
        for (DWORD pos = 0; pos < n;) {
            DWORD wrote;
            if (!t->a->WriteFile(t->out, buf + pos, n - pos, &wrote, NULL))
                return t->a->GetLastError();
            if (!wrote)
                return ERROR_WRITE_FAULT;
            pos += wrote;
        }
        advance(t, n);
        count -= n;
    }
    return 0;
}

static DWORD copy_range(struct transfer *t, LONGLONG offset, LONGLONG count) {
    DWORD err;
    while (count && t->use_chunk) {
        if (cancelled(t))
            return ERROR_OPERATION_ABORTED;
        ULONG n = (ULONG)(count > chunk_size ? chunk_size : count);
        LARGE_INTEGER at;
        at.QuadPart = offset;
        IO_STATUS_BLOCK io;
        NTSTATUS status = t->a->NtCopyFileChunk(t->in, t->out, NULL, &io, n, &at, &at, NULL, NULL, 0);
        if (status == 0x103) {
            if (t->a->WaitForSingleObject(t->out, INFINITE) != WAIT_OBJECT_0)
                return t->a->GetLastError();
            status = io.Status;
        }
        if (status < 0) {
            err = t->a->RtlNtStatusToDosError(status);
            if (!unavailable(err))
                return err;
            t->use_chunk = FALSE;
            break;
        }
        if (io.Information != n)
            return ERROR_HANDLE_EOF;
        advance(t, n);
        offset += n;
        count -= n;
    }
    if (!count)
        return 0;
    if (count <= (64 << 10) && !t->buffer) {
        // Small ordinary files and small ADS share the process heap's size classes.
        HANDLE heap = t->a->GetProcessHeap();
        BYTE *buf = t->a->HeapAlloc(heap, 0, (SIZE_T)count);
        if (!buf) return ERROR_OUTOFMEMORY;
        err = buffered_range(t, offset, count, buf, (DWORD)count);
        t->a->HeapFree(heap, 0, buf);
        return err;
    }
    err = buffer(t);
    return err ? err : buffered_range(t, offset, count, t->buffer, buffer_size);
}

struct slot {
    HANDLE event;
    IO_STATUS_BLOCK io;
    LARGE_INTEGER at;
    ULONG length, logical;
    BOOL pending;
};
static DWORD finish(struct transfer *t, struct slot *s) {
    if (!s->length)
        return 0;
    while (s->pending) {
        if (cancelled(t))
            return ERROR_OPERATION_ABORTED;
        DWORD w = t->a->WaitForSingleObject(s->event, 40);
        if (w == WAIT_TIMEOUT)
            continue;
        if (w != WAIT_OBJECT_0)
            return t->a->GetLastError();
        s->pending = FALSE;
    }
    if (s->io.Status < 0)
        return t->a->RtlNtStatusToDosError(s->io.Status);
    if (s->io.Information != s->length)
        return ERROR_HANDLE_EOF;
    advance(t, s->logical);
    s->length = 0;
    return 0;
}
struct queue {
    HANDLE in, out;
    struct slot *slots;
    ULONG block;
    unsigned depth, next, pending;
    BOOL reduced;
};
static BOOL resource_error(DWORD err) {
    return err == ERROR_NOT_ENOUGH_MEMORY || err == ERROR_OUTOFMEMORY ||
           err == ERROR_NO_SYSTEM_RESOURCES || err == ERROR_NOT_ENOUGH_QUOTA;
}
// No bytes from a failed slot have been credited. Its explicit offset is
// independent of all other slots, including ones that completed out of order.
static DWORD finish_chunk(struct transfer *t, struct queue *q, struct slot *s) {
    DWORD err = finish(t, s);
    if (!err || s->pending || s->length <= chunk_size ||
        !(unavailable(err) || resource_error(err) || err == ERROR_HANDLE_EOF))
        return err;
    q->block = chunk_size;
    q->reduced = TRUE;
    err = copy_range(t, s->at.QuadPart, s->length);
    s->length = 0;
    return err;
}
static DWORD enqueue(struct transfer *t, struct queue *q, LONGLONG start, LONGLONG end) {
    DWORD err;
    for (LONGLONG at = start; at < end;) {
        struct slot *s = &q->slots[q->next];
        if (s->pending)
            --q->pending;
        if ((err = finish_chunk(t, q, s)))
            return err;
        if (cancelled(t))
            return ERROR_OPERATION_ABORTED;
        if (!s->event) {
            s->event = t->a->CreateEventW(NULL, FALSE, FALSE, NULL);
            if (!s->event)
                return t->a->GetLastError();
        }
        s->at.QuadPart = at;
        s->length = (ULONG)(end - at > q->block ? q->block : end - at);
        s->logical = s->length;
        NTSTATUS status = t->a->NtCopyFileChunk(q->in, q->out, s->event, &s->io, s->length, &s->at,
                                                &s->at, NULL, NULL, 0);
        if (status < 0) {
            err = t->a->RtlNtStatusToDosError(status);
            if (s->length > chunk_size && (resource_error(err) || unavailable(err))) {
                s->length = 0;
                q->block = chunk_size;
                q->reduced = TRUE;
                continue;
            }
            if (!t->p->requested || q->depth <= 4 || !resource_error(err))
                return err;
            // The failed submission owns no bytes. Reap the other offsets
            // before shrinking the ring and retry this exact offset.
            s->length = 0;
            for (unsigned j = 0; j < q->depth; ++j)
                if ((err = finish_chunk(t, q, &q->slots[j])))
                    return err;
            q->reduced = TRUE;
            q->depth /= 2;
            q->pending = q->next = 0;
            continue;
        }
        if (s->length > t->p->peak_request)
            t->p->peak_request = s->length;
        s->pending = status == 0x103;
        at += s->length;
        if (s->pending) {
            if (++q->pending > t->p->peak)
                t->p->peak = q->pending;
            q->next = (q->next + 1) % q->depth;
        }
    }
    return 0;
}
// Send the last short range through the same noncached handle, then trim the
// private staging stream. Switching to cached data I/O here can flush the bulk.
static DWORD unaligned_tail(struct transfer *t, struct queue *q, LONGLONG at, DWORD logical) {
    enum { alignment = 65536 };
    DWORD err = buffer(t);
    if (err || (err = seek(t, t->in, at)))
        return err;
    for (DWORD pos = 0; pos < logical;) {
        DWORD n;
        if (!t->a->ReadFile(t->in, t->buffer + pos, logical - pos, &n, NULL))
            return t->a->GetLastError();
        if (!n)
            return ERROR_HANDLE_EOF;
        pos += n;
    }
    for (DWORD i = logical; i < alignment; ++i)
        t->buffer[i] = 0;
    if (cancelled(t))
        return ERROR_OPERATION_ABORTED;
    struct slot *s = &q->slots[0];
    s->at.QuadPart = at;
    s->length = alignment;
    s->logical = logical;
    NTSTATUS st =
        t->a->write_at(q->out, s->event, NULL, NULL, &s->io, t->buffer, alignment, &s->at, NULL);
    if (st < 0)
        return t->a->RtlNtStatusToDosError(st);
    s->pending = st == 0x103;
    return finish(t, s);
}
struct range_page {
    FILE_ALLOCATED_RANGE_BUFFER ranges[32];
    DWORD count;
    BOOL more;
};
static DWORD sparse_data(struct transfer *t, LONGLONG size, const struct range_page *page,
                         struct queue *q);
static BOOL local_device(struct transfer *t, HANDLE h);
static unsigned stream_depth(struct transfer *t, LONGLONG size) {
    MEMORYSTATUSEX memory;
    memory.dwLength = sizeof(memory);
    if (!local_device(t, t->in) || !t->a->GlobalMemoryStatusEx(&memory))
        return 4;
    // Limit this job to a sixteenth of available physical memory and an
    // eighth of the file. The byte budget represents outstanding I/O.
    ULONGLONG budget = memory.ullAvailPhys / 16;
    if (budget > (ULONGLONG)size / 8)
        budget = (ULONGLONG)size / 8;
    unsigned depth = 4;
    while (depth < 64 && depth * 2 <= t->p->requested &&
           (ULONGLONG)(depth * 2) * (16u << 20) <= budget)
        depth *= 2;
    return depth;
}
// Only compare equal spans, and measure through completion. All the bytes
// used for probing belong to the copy. Changing the ring size at a drained
// boundary preserves offset accounting and cancellation.
static DWORD timed_span(struct transfer *t, struct queue *q, LONGLONG at, LONGLONG length,
                        LONGLONG *ticks) {
    LARGE_INTEGER start, end;
    q->next = q->pending = 0;
    t->a->QueryPerformanceCounter(&start);
    DWORD err = enqueue(t, q, at, at + length);
    for (unsigned j = 0; !err && j < q->depth; ++j)
        err = finish_chunk(t, q, &q->slots[j]);
    t->a->QueryPerformanceCounter(&end);
    *ticks = end.QuadPart - start.QuadPart;
    return err;
}
struct shape {
    unsigned depth;
    ULONG block;
};
static DWORD probe(struct transfer *t, struct queue *q, struct shape shape,
                   LONGLONG *at, LONGLONG span, LONGLONG *ticks) {
    q->depth = shape.depth;
    q->block = shape.block;
    DWORD err = timed_span(t, q, *at, span, ticks);
    if (!err)
        *at += span;
    return err;
}
static DWORD tune_stream(struct transfer *t, struct queue *q, LONGLONG size) {
    const LONGLONG budget = (LONGLONG)q->depth * q->block;
    struct shape best = {4, chunk_size};
    BOOL try_larger = size >= (4LL << 30);
    LONGLONG at = 0, span = 0, best_ticks = 0;
    DWORD err;
    // Compare one wider ring and one larger request at the same byte budget.
    // Probe only the next doubling. Leave at least one span for the winner.
    // With only one doubling available, probing cost more than it saved on
    // the 1 GiB workload. Spend that budget on the ordinary four-slot stream.
    for (LONGLONG next = 2LL * best.depth * best.block;
         budget >= (256LL << 20) && next <= budget; next *= 2) {
        BOOL compare_blocks = try_larger && best.block < (256u << 20);
        if (size - at < (compare_blocks ? 4 : 3) * next)
            break;
        struct shape wider = {best.depth * 2, best.block};
        struct shape larger = {best.depth, best.block * 2};
        LONGLONG baseline, ticks;
        span = next;
        if ((err = probe(t, q, best, &at, span, &baseline)) || q->reduced)
            goto rest;
        best_ticks = baseline;
        if ((err = probe(t, q, wider, &at, span, &ticks)) || q->reduced)
            goto rest;
        if (ticks < best_ticks - best_ticks / 20) {
            best = wider;
            best_ticks = ticks;
        }
        if (compare_blocks) {
            if ((err = probe(t, q, larger, &at, span, &ticks)) || q->reduced)
                goto rest;
            if (ticks < best_ticks - best_ticks / 20) {
                best = larger;
                best_ticks = ticks;
            } else {
                try_larger = FALSE;
            }
        }
        if (best_ticks == baseline)
            break;
    }
    q->depth = best.depth;
    q->block = best.block;
    while (best_ticks && (LONGLONG)q->depth * q->block > 4LL * chunk_size && size - at >= 2 * span) {
        LONGLONG ticks;
        if ((err = timed_span(t, q, at, span, &ticks)))
            return err;
        at += span;
        if (q->reduced)
            break;
        if (ticks > best_ticks + best_ticks / 3) {
            if (q->block > chunk_size)
                q->block /= 2;
            else
                q->depth /= 2;
        }
    }
    err = 0;
rest:
    if (err)
        return err;
    q->next = q->pending = 0;
    err = enqueue(t, q, at, size);
    t->p->settled = q->depth;
    return err;
}
static DWORD pipeline(struct transfer *t, LONGLONG size, const struct range_page *page, BOOL direct) {
    const struct api *a = t->a;
    HANDLE in, out;
    if (open_copy(a, &in, NULL, t->in, FALSE, FALSE, asynchronous, 0))
        return ERROR_NOT_SUPPORTED;
    if (open_copy(a, &out, NULL, t->out, TRUE, FALSE, direct ? unbuffered_async : asynchronous, 0)) {
        a->CloseHandle(in);
        return ERROR_NOT_SUPPORTED;
    }
    unsigned depth = direct || size >= (128LL << 20) ? 4 : 16;
    if (t->p->requested && !direct && !page && size >= (1LL << 30))
        depth = stream_depth(t, size);
    ULONG block = direct ? (4u << 20) : (size < (128LL << 20) ? (1u << 20) : (16u << 20));
    if (!direct && !page && !t->p->adaptive && t->p->request_mib && size >= (128LL << 20)) {
        unsigned mib = t->p->request_mib;
        if (mib >= 16 && mib <= 256 && !(mib & (mib - 1))) {
            unsigned budget = depth * 16;
            if (mib > budget)
                mib = budget;
            block = mib << 20;
            depth = budget / mib;
        }
    }
    struct slot local[16], *slots = local;
    if (depth > 16) {
        slots = a->VirtualAlloc(NULL, depth * sizeof(*slots), MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
        if (!slots) {
            slots = local;
            depth = 16;
        }
    }
    struct queue q = {in, out, slots, block, depth, 0, 0, FALSE};
    for (unsigned j = 0; j < depth; ++j) {
        slots[j].event = NULL;
        slots[j].pending = FALSE;
        slots[j].length = 0;
    }
    DWORD err = 0;
    LONGLONG bulk = direct ? size & ~65535LL : size;
    if (t->p->adaptive && t->p->requested && !page && !direct &&
        size >= (1LL << 30) && depth > 4)
        err = tune_stream(t, &q, bulk);
    else
        err = page ? sparse_data(t, size, page, &q) : enqueue(t, &q, 0, bulk);
    if (err)
        goto drain;
    for (unsigned j = 0; j < depth; ++j)
        if ((err = finish_chunk(t, &q, &slots[j])))
            break;
    if (!err && bulk < size) {
        err = unaligned_tail(t, &q, bulk, (DWORD)(size - bulk));
        if (!err)
            err = set_length(t, size);
    }
drain:
    t->p->block_mib = q.block >> 20;
    if (err) {
        a->CancelIoEx(in, NULL);
        a->CancelIoEx(out, NULL);
    }
    for (unsigned j = 0; j < depth; ++j) {
        if (slots[j].pending)
            a->WaitForSingleObject(slots[j].event, INFINITE);
        if (slots[j].event)
            a->CloseHandle(slots[j].event);
    }
    if (slots != local)
        a->VirtualFree(slots, 0, MEM_RELEASE);
    a->CloseHandle(out);
    a->CloseHandle(in);
    return err;
}

static DWORD query_ranges(struct transfer *t, LONGLONG cursor, LONGLONG size, struct range_page *page) {
    FILE_ALLOCATED_RANGE_BUFFER query;
    query.FileOffset.QuadPart = cursor;
    query.Length.QuadPart = size - cursor;
    DWORD bytes = 0;
    BOOL ok = t->a->DeviceIoControl(t->in, FSCTL_QUERY_ALLOCATED_RANGES, &query, sizeof(query),
                                    page->ranges, sizeof(page->ranges), &bytes, NULL);
    if (!ok && t->a->GetLastError() != ERROR_MORE_DATA)
        return t->a->GetLastError();
    if ((!ok && !bytes) || bytes % sizeof(page->ranges[0]) || bytes > sizeof(page->ranges))
        return ERROR_INVALID_DATA;
    page->count = bytes / sizeof(page->ranges[0]);
    page->more = !ok;
    return 0;
}
// Walk each allocated extent once. The IOCP producer may split one extent
// across several slots and still have older extents in flight at a page boundary.
struct range_cursor {
    const struct range_page *page;
    struct range_page next;
    DWORD index;
    LONGLONG pos, end;
};
static DWORD next_extent(struct transfer *t, struct range_cursor *c, LONGLONG size) {
    if (c->index == c->page->count) {
        if (!c->page->more || c->end == size) {
            c->pos = c->end = size;
            return 0;
        }
        DWORD err = query_ranges(t, c->end, size, &c->next);
        if (err)
            return err;
        c->page = &c->next;
        c->index = 0;
        if (!c->page->count) {
            c->pos = c->end = size;
            return 0;
        }
    }
    const FILE_ALLOCATED_RANGE_BUFFER *range = &c->page->ranges[c->index++];
    LONGLONG at = range->FileOffset.QuadPart, len = range->Length.QuadPart;
    if (at < c->end || at >= size || len <= 0)
        return ERROR_INVALID_DATA;
    c->pos = at;
    c->end = len > size - at ? size : at + len;
    return 0;
}
static DWORD sparse_data(struct transfer *t, LONGLONG size, const struct range_page *page,
                         struct queue *q) {
    struct range_cursor c;
    c.page = page;
    c.index = 0;
    c.pos = c.end = 0;
    while (c.end < size) {
        if (cancelled(t))
            return ERROR_OPERATION_ABORTED;
        DWORD err = next_extent(t, &c, size);
        if (err || c.pos == size)
            return err;
        err = q ? enqueue(t, q, c.pos, c.end) : copy_range(t, c.pos, c.end - c.pos);
        if (err)
            return err;
    }
    return 0;
}
// Fixed-width loads work with unaligned input. Clang lowers these to SSE2 or
// NEON in the baseline function and AVX2 in the runtime-selected x64 variant.
static __attribute__((always_inline)) inline BOOL zero_vectors(const BYTE *buf, DWORD n) {
    typedef unsigned char cache_line __attribute__((ext_vector_type(64)));
    while (n >= 64) {
        DWORD bytes = n < 4096 ? n & ~63u : 4096;
        cache_line bits = {0};
        for (DWORD i = 0; i < bytes; i += 64) {
            cache_line line;
            __builtin_memcpy(&line, buf + i, sizeof(line));
            bits |= line;
        }
        if (__builtin_reduce_or(bits))
            return FALSE;
        buf += bytes;
        n -= bytes;
    }
    for (DWORD i = 0; i < n; ++i)
        if (buf[i])
            return FALSE;
    return TRUE;
}
static BOOL all_zero(const BYTE *buf, DWORD n) {
    return zero_vectors(buf, n);
}
#if defined(__x86_64__)
__attribute__((target("avx2"))) static BOOL all_zero_avx2(const BYTE *buf, DWORD n) {
    return zero_vectors(buf, n);
}
#endif
typedef BOOL (*zero_check)(const BYTE *, DWORD);
static zero_check zero_checker(const struct api *a) {
#if defined(__x86_64__)
    if (a->IsProcessorFeaturePresent(PF_AVX2_INSTRUCTIONS_AVAILABLE))
        return all_zero_avx2;
#endif
    return all_zero;
}
static BOOL zero_sample(struct transfer *t, LONGLONG at) {
    BYTE sample[256];
    DWORD n;
    return !seek(t, t->in, at) && t->a->ReadFile(t->in, sample, sizeof(sample), &n, NULL) &&
           n == sizeof(sample) && all_zero(sample, n);
}
static BOOL is_ntfs(const struct api *a, HANDLE h) {
    WCHAR name[16];
    return a->GetVolumeInformationByHandleW(h, NULL, 0, NULL, NULL, NULL, name, 16) && name[0] == 'N' &&
           name[1] == 'T' && name[2] == 'F' && name[3] == 'S' && !name[4];
}
static BOOL local_device(struct transfer *t, HANDLE h) {
    struct { ULONG device, flags; } info;
    IO_STATUS_BLOCK io;
    return t->a->query_volume(h, &io, &info, sizeof(info), 4) == 0 && !(info.flags & 0x10);
}
// NTFS returns zeros between valid data length and EOF. Require a complete
// contiguous reply under the source or destination handle's lock.
static LONGLONG valid_prefix(struct transfer *t, HANDLE h, LONGLONG start, LONGLONG length) {
    LONGLONG end = start + length;
    if (!is_ntfs(t->a, h))
        return end;
    struct {
        LONGLONG at, length;
        ULONG usage, padding;
    } input = {start, length, 1, 0};
    struct {
        ULONG flags, total, count, reserved;
        struct {
            LONGLONG at, length;
            ULONG usage, padding;
        } regions[2];
    } out;
    DWORD bytes;
    if (!t->a->DeviceIoControl(h, FSCTL_QUERY_FILE_REGIONS, &input, sizeof(input), &out, sizeof(out),
                               &bytes, NULL) ||
        bytes < offsetof(__typeof__(out), regions) || !out.count || out.count > 2 ||
        out.total != out.count ||
        bytes != offsetof(__typeof__(out), regions) + out.count * sizeof(out.regions[0]))
        return end;
    LONGLONG cursor = start, valid = end;
    for (ULONG i = 0; i < out.count; ++i) {
        if (out.regions[i].at != cursor || out.regions[i].length <= 0 ||
            out.regions[i].length > end - cursor || out.regions[i].usage > 1)
            return end;
        if (i + 1 == out.count && out.regions[i].usage == 0)
            valid = cursor;
        cursor += out.regions[i].length;
    }
    return cursor == end ? valid : end;
}
static DWORD scan_range(struct transfer *t, LONGLONG start, LONGLONG size, LONGLONG *end_of_data) {
    DWORD err = buffer(t);
    if (err || (err = seek(t, t->in, start)))
        return err;
    zero_check check = zero_checker(t->a);
    *end_of_data = 0;
    for (LONGLONG pos = start; pos < size;) {
        if (cancelled(t))
            return ERROR_OPERATION_ABORTED;
        DWORD n = 0, want = (DWORD)(size - pos > buffer_size ? buffer_size : size - pos);
        if (!t->a->ReadFile(t->in, t->buffer, want, &n, NULL))
            return t->a->GetLastError();
        if (!n)
            return ERROR_HANDLE_EOF;
        pos += n;
        if (!check(t->buffer, n))
            *end_of_data = pos;
    }
    return 0;
}
struct scan_job {
    struct transfer transfer;
    LONGLONG start, end, last_data;
    HANDLE event;
    DWORD error;
};
static VOID CALLBACK scan_worker(PTP_CALLBACK_INSTANCE instance, void *context) {
    struct scan_job *job = context;
    struct transfer *t = &job->transfer;
    t->a->SetEventWhenCallbackReturns(instance, job->event);
    HANDLE in;
    job->error = open_copy(t->a, &in, NULL, t->in, FALSE, FALSE, synchronous, 0);
    if (!job->error) {
        t->in = in;
        job->error = scan_range(t, job->start, job->end, &job->last_data);
        if (t->buffer)
            t->a->VirtualFree(t->buffer, 0, MEM_RELEASE);
        t->a->CloseHandle(in);
    }
}
static DWORD scan_tail(struct transfer *t, LONGLONG start, LONGLONG size, LONGLONG *end_of_data) {
    LONGLONG last = 0;
    if (size - start < (128LL << 20)) {
        DWORD err = scan_range(t, start, size, &last);
        *end_of_data = last > start ? last : start;
        return err;
    }
    // Each reader reopens the locked source object and owns its file pointer.
    // The calling thread scans the remainder and joins every submitted reader.
    struct scan_job jobs[7];
    unsigned readers = 4;
    if (t->p->independent && !t->p->batch && size - start >= (256LL << 20)) {
        DWORD_PTR affinity, system;
        if (t->a->GetProcessAffinityMask((HANDLE)(LONG_PTR)-1, &affinity, &system)) {
            unsigned cpus = 0;
            while (affinity && cpus < 8) { affinity &= affinity - 1; ++cpus; }
            LONGLONG spans = (size - start) / (64LL << 20);
            readers = spans < cpus ? (unsigned)spans : cpus;
            if (!readers) readers = 1;
        }
    }
    LONGLONG stride = ((size - start) / readers) & ~((LONGLONG)buffer_size - 1);
    LONGLONG cursor = start;
    unsigned n = 0;
    for (; n + 1 < readers; ++n) {
        struct scan_job *job = &jobs[n];
        job->transfer = *t;
        job->transfer.buffer = NULL;
        job->start = cursor;
        job->end = cursor + stride;
        job->last_data = 0;
        job->event = t->a->CreateEventW(NULL, FALSE, FALSE, NULL);
        if (!job->event)
            break;
        if (!t->a->TrySubmitThreadpoolCallback(scan_worker, job, NULL)) {
            t->a->CloseHandle(job->event);
            break;
        }
        cursor += stride;
    }
    DWORD err = scan_range(t, cursor, size, &last);
    for (unsigned i = 0; i < n; ++i) {
        t->a->WaitForSingleObject(jobs[i].event, INFINITE);
        t->a->CloseHandle(jobs[i].event);
        if (!err && jobs[i].error) {
            if (cancelled(t))
                err = ERROR_OPERATION_ABORTED;
            else
                err = scan_range(t, jobs[i].start, jobs[i].end, &jobs[i].last_data);
        }
        if (jobs[i].last_data > last)
            last = jobs[i].last_data;
    }
    *end_of_data = last > start ? last : start;
    return err;
}
// Samples select candidates. A locked NTFS source can certify its unwritten tail;
// scan every byte in any remaining candidate before omitting destination writes.
static DWORD zero_tail(struct transfer *t, LONGLONG size, LONGLONG *prefix) {
    *prefix = size;
    if (!zero_sample(t, size - 256) || !zero_sample(t, size - size / 8))
        return 0;
    LONGLONG valid = valid_prefix(t, t->in, 0, size);
    if (valid < size && size - valid >= (8LL << 20) &&
        valid_prefix(t, t->out, valid, size - valid) == valid) {
        *prefix = valid;
        return 0;
    }
    LONGLONG start = size - size / 8;
    for (LONGLONG candidate = (size / 2) & ~65535LL; candidate; candidate = (candidate / 2) & ~65535LL) {
        if (!zero_sample(t, candidate))
            break;
        start = candidate;
    }
    if (start == 65536 && zero_sample(t, 0))
        start = 0;
    LONGLONG end_of_data;
    DWORD err = scan_tail(t, start, size, &end_of_data);
    if (err)
        return err;
    if (size - end_of_data >= (8LL << 20)) {
        FILE_ZERO_DATA_INFORMATION zeros;
        zeros.FileOffset.QuadPart = end_of_data;
        zeros.BeyondFinalZero.QuadPart = size;
        DWORD n;
        if (valid_prefix(t, t->out, end_of_data, size - end_of_data) == end_of_data ||
            t->a->DeviceIoControl(t->out, FSCTL_SET_ZERO_DATA, &zeros, sizeof(zeros), NULL, 0, &n, NULL))
            *prefix = end_of_data;
    }
    return 0;
}
#include "iocp.h"

// A fresh, ordinary NTFS staging file reads as zero past valid data length.
// Certify a large interior span before writing either side. Samples only select
// a candidate; scan_tail reads every byte after last_data in that span.
static DWORD copy_zero_middle(struct transfer *t, LONGLONG size, BOOL *copied) {
    *copied = FALSE;
    if (size < (128LL << 20))
        return 0;
    LONGLONG step = (size / 16) & ~65535LL;
    LONGLONG first = step * 8, last = first;
    if (!zero_sample(t, first))
        return 0;
    if (!is_ntfs(t->a, t->in) || !local_device(t, t->out))
        return 0;
    while (first >= step && zero_sample(t, first - step))
        first -= step;
    while (last <= size - step - 256 && zero_sample(t, last + step))
        last += step;
    if (last - first < (64LL << 20) || valid_prefix(t, t->out, first, last - first) != first)
        return 0;
    LONGLONG last_data;
    DWORD err = scan_tail(t, first, last, &last_data);
    if (err || last - last_data < (64LL << 20))
        return err;
    *copied = TRUE;
    LONGLONG before = t->p->done;
    struct range_page spans;
    spans.count = 0;
    spans.more = FALSE;
    if (last_data) {
        spans.ranges[0].FileOffset.QuadPart = 0;
        spans.ranges[0].Length.QuadPart = last_data;
        spans.count++;
    }
    spans.ranges[spans.count].FileOffset.QuadPart = last;
    spans.ranges[spans.count++].Length.QuadPart = size - last;
    if (t->p->independent)
        err = rw_stream(t, size, FALSE, TRUE, 0, &spans, NULL);
    else
        err = t->use_chunk ? pipeline(t, size, &spans, FALSE) : ERROR_NOT_SUPPORTED;
    if ((t->p->independent ? rw_fallback(err) : unavailable(err)) && t->p->done == before) {
        err = copy_range(t, 0, last_data);
        if (!err)
            err = copy_range(t, last, size - last);
    }
    if (!err) {
        advance(t, last - last_data);
        t->p->method = 4; // verified interior zero span
    }
    return err;
}

static DWORD data(struct transfer *t, LONGLONG size, DWORD attr) {
    BOOL sparse = (attr & FILE_ATTRIBUTE_SPARSE_FILE) != 0;
    LONGLONG before = t->p->done;
    DWORD n, err;
    if (sparse && !t->a->DeviceIoControl(t->out, FSCTL_SET_SPARSE, NULL, 0, NULL, 0, &n, NULL)) {
        err = t->a->GetLastError();
        if (!unavailable(err))
            return err;
        // A filesystem without sparse support receives every logical byte.
        sparse = FALSE;
    }
    if (!size)
        return 0;
    if (sparse || size >= (8 << 20)) {
        if ((err = set_length(t, size)))
            return err;
    }
    if (sparse) {
        struct range_page first;
        err = query_ranges(t, 0, size, &first);
        if (!err) {
            BOOL use_queue = first.more || first.count > 8;
            for (DWORD i = 0; !use_queue && i < first.count; ++i)
                use_queue = first.ranges[i].Length.QuadPart >= (8LL << 20);
            if (use_queue && size >= (32LL << 20) && t->p->independent &&
                local_device(t, t->in) && local_device(t, t->out)) {
                err = rw_stream(t, size, FALSE, TRUE, 0, &first, NULL);
                if (!err) {
                    t->p->method = 5;
                    return 0;
                }
                if (!rw_fallback(err) || t->p->done != before)
                    return err;
            } else if (use_queue && size >= (32LL << 20) && t->use_chunk) {
                err = pipeline(t, size, &first, FALSE);
                if (!unavailable(err) || t->p->done != before)
                    return err;
            }
            err = sparse_data(t, size, &first, NULL);
        }
        if (!unavailable(err) || t->p->done != before)
            return err;
        return copy_range(t, 0, size);
    }
    if (size >= (8 << 20)) {
        // A 64-KiB-aligned prefix covers conventional ReFS allocation units.
        LONGLONG aligned = size & ~(LONGLONG)65535;
        struct {
            HANDLE FileHandle;
            LARGE_INTEGER SourceFileOffset, TargetFileOffset, ByteCount;
        } x;
        x.FileHandle = t->in;
        x.SourceFileOffset.QuadPart = x.TargetFileOffset.QuadPart = 0;
        LONGLONG cloned = 0;
        while (cloned < aligned) {
            if (cancelled(t))
                return ERROR_OPERATION_ABORTED;
            x.SourceFileOffset.QuadPart = x.TargetFileOffset.QuadPart = cloned;
            x.ByteCount.QuadPart = aligned - cloned > 1LL << 30 ? 1LL << 30 : aligned - cloned;
            if (!t->a->DeviceIoControl(
                    t->out, CTL_CODE(FILE_DEVICE_FILE_SYSTEM, 209, METHOD_BUFFERED, FILE_WRITE_DATA), &x,
                    sizeof(x), NULL, 0, &n, NULL))
                break;
            cloned += x.ByteCount.QuadPart;
            advance(t, x.ByteCount.QuadPart);
        }
        if (cloned) {
            t->p->method = 2;
            return copy_range(t, cloned, size - cloned);
        }
    }
    LONGLONG prefix = size;
    // Do not add seek-and-read round trips to remote sources.
    BOOL local_source = (size >= (32LL << 20) || (t->p->independent && size >= (8LL << 20))) &&
                        local_device(t, t->in);
    if (size >= (32LL << 20) && local_source) {
        if ((err = zero_tail(t, size, &prefix)))
            return err;
        if (prefix == size) {
            BOOL copied;
            err = copy_zero_middle(t, size, &copied);
            if (err || copied)
                return err;
        }
    }
    if (prefix >= (8 << 20) && t->p->independent) {
        BOOL local = local_source && local_device(t, t->out);
        // Samples choose whether full-buffer verification is worth its cost.
        // Only a complete source check and a certified-zero fresh target allow omission.
        zero_check check = NULL;
        if (local && prefix == size && size >= (128LL << 20) &&
            (size < (2LL << 30) || t->p->batch || t->p->adaptive) &&
            zero_sample(t, size / 8) && zero_sample(t, (size / 8) * 3) &&
            valid_prefix(t, t->out, 0, size) == 0)
            check = zero_checker(t->a);
        BOOL direct = local && !check && !t->p->batch && prefix == size && size >= (64LL << 20) &&
                      !(attr & (FILE_ATTRIBUTE_COMPRESSED | FILE_ATTRIBUTE_ENCRYPTED | FILE_ATTRIBUTE_INTEGRITY_STREAM)) &&
                      is_ntfs(t->a, t->out);
        LONGLONG bulk = direct ? prefix & ~65535LL : prefix;
        err = rw_stream(t, bulk, direct, local, 0, NULL, check);
        if (direct && unavailable(err)) {
            // All completions were drained. Replay on the private target and
            // suppress the bytes already credited by the noncached attempt.
            bulk = prefix;
            err = rw_stream(t, bulk, FALSE, local, t->p->done - before, NULL, NULL);
        }
        if (!err && bulk < prefix)
            err = copy_range(t, bulk, prefix - bulk);
        if (!err)
            t->p->method = 5;
        else if (t->p->done == before && rw_fallback(err))
            err = copy_range(t, 0, prefix);
    } else if (prefix >= (8 << 20) && t->use_chunk) {
        // Keep sustained large writes cached: under storage contention, a noncached
        // stream puts the entire device write latency on the foreground copy.
        BOOL direct = !t->p->batch && prefix == size && size >= (64LL << 20) && size < (256LL << 20) &&
                      local_device(t, t->out) &&
                      !(attr & (FILE_ATTRIBUTE_COMPRESSED | FILE_ATTRIBUTE_ENCRYPTED |
                                FILE_ATTRIBUTE_INTEGRITY_STREAM)) &&
                      is_ntfs(t->a, t->out);
        err = pipeline(t, prefix, NULL, direct);
        if (direct && unavailable(err)) {
            LONGLONG aligned = prefix & ~65535LL;
            if (t->p->done == before)
                err = pipeline(t, prefix, NULL, FALSE);
            else if (aligned < prefix && t->p->done - before == aligned) {
                // All bulk writes are drained. A filter can decline the padded
                // final write even though it accepted the noncached bulk.
                err = copy_range(t, aligned, prefix - aligned);
                if (!err)
                    err = set_length(t, prefix);
            }
        }
        if (!err)
            t->p->method = 1;
        else if (!unavailable(err) || t->p->done != before)
            return err;
        else
            err = copy_range(t, 0, prefix);
    } else
        err = copy_range(t, 0, prefix);
    if (!err && prefix < size)
        t->p->method = 3;
    return err;
}

static DWORD volume_feature(struct transfer *t, DWORD feature, DWORD original) {
    DWORD flags;
    if (!t->a->GetVolumeInformationByHandleW(t->in, NULL, 0, NULL, NULL, &flags, NULL, 0))
        return t->a->GetLastError();
    return flags & feature ? original : 0;
}
static DWORD copy_ea(struct transfer *t, ULONG total) {
    // The filesystem's query size is a hint; request a complete list in one call.
    ULONG cap = total < 4096 ? 4096 : total;
    IO_STATUS_BLOCK io;
    while (cap <= 16u << 20) {
        BYTE *buf = t->a->VirtualAlloc(NULL, cap, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
        if (!buf)
            return ERROR_OUTOFMEMORY;
        NTSTATUS st = t->a->query_ea(t->in, &io, buf, cap, FALSE, NULL, 0, NULL, TRUE);
        if (!st && io.Information > 0 && io.Information <= cap) {
            ULONG bytes = (ULONG)io.Information;
            st = t->a->set_ea(t->out, &io, buf, bytes);
        }
        t->a->VirtualFree(buf, 0, MEM_RELEASE);
        if ((ULONG)st != 0x80000005 && (ULONG)st != 0xc0000023)
            return st ? t->a->RtlNtStatusToDosError(st) : 0;
        cap *= 2;
    }
    return ERROR_BUFFER_OVERFLOW;
}
static WCHAR *stream_path(const struct api *a, const WCHAR *base, const WCHAR *suffix, DWORD bytes) {
    size_t n = 0;
    while (base[n])
        ++n;
    WCHAR *result =
        a->VirtualAlloc(NULL, (n + 1) * sizeof(WCHAR) + bytes, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
    if (result) {
        for (size_t i = 0; i < n; ++i)
            result[i] = base[i];
        for (size_t i = 0; i < bytes / sizeof(WCHAR); ++i)
            result[n + i] = suffix[i];
        result[n + bytes / sizeof(WCHAR)] = 0;
    }
    return result;
}
// FileNetworkOpenInformation returns attributes, times and EOF together without
// asking the filesystem to resolve a full name or enumerate data streams.
static DWORD describe(struct transfer *t, HANDLE h, FILE_BASIC_INFO *basic, LONGLONG *size) {
    struct {
        LARGE_INTEGER creation, access, write, change, allocation, end;
        ULONG attributes;
    } info;
    IO_STATUS_BLOCK io;
    NTSTATUS st = t->a->NtQueryInformationFile(h, &io, &info, sizeof(info), 34);
    if (st == 0) {
        basic->CreationTime = info.creation;
        basic->LastAccessTime = info.access;
        basic->LastWriteTime = info.write;
        basic->ChangeTime = info.change;
        basic->FileAttributes = info.attributes;
        *size = info.end.QuadPart;
        return 0;
    }
    FILE_STANDARD_INFO standard;
    if (!t->a->GetFileInformationByHandleEx(h, FileBasicInfo, basic, sizeof(*basic)) ||
        !t->a->GetFileInformationByHandleEx(h, FileStandardInfo, &standard, sizeof(standard)))
        return t->a->GetLastError();
    *size = standard.EndOfFile.QuadPart;
    return 0;
}

static DWORD named_data(struct transfer *t, const WCHAR *src, const WCHAR *dst,
                        const FILE_STREAM_INFO *stream) {
    const struct api *a = t->a;
    DWORD bytes = stream->StreamNameLength;
    if (!bytes || bytes % 2 || stream->StreamName[0] != ':')
        return ERROR_INVALID_DATA;
    for (DWORD i = 0; i < bytes / 2; ++i) {
        WCHAR ch = stream->StreamName[i];
        if (!ch || ch == '/' || ch == 92)
            return ERROR_INVALID_DATA;
    }
    WCHAR *from = stream_path(a, src, stream->StreamName, bytes);
    WCHAR *to = stream_path(a, dst, stream->StreamName, bytes);
    DWORD err = ERROR_OUTOFMEMORY;
    HANDLE in, out;
    if (from && to && !(err = open_copy(a, &in, from, NULL, FALSE, FALSE, synchronous, 0))) {
        if (!(err = open_copy(a, &out, to, NULL, TRUE, FALSE, synchronous, 0))) {
            struct transfer part = {a, t->p, in, out, NULL, t->use_chunk};
            FILE_BASIC_INFO basic;
            LONGLONG size;
            err = describe(&part, in, &basic, &size);
            if (!err)
                err = data(&part, size, basic.FileAttributes);
            if (part.buffer)
                a->VirtualFree(part.buffer, 0, MEM_RELEASE);
            if (!a->CloseHandle(out) && !err)
                err = a->GetLastError();
        }
        a->CloseHandle(in);
    }
    if (from)
        a->VirtualFree(from, 0, MEM_RELEASE);
    if (to)
        a->VirtualFree(to, 0, MEM_RELEASE);
    return err;
}
static DWORD metadata(struct transfer *t, const WCHAR *src, const WCHAR *dst) {
    IO_STATUS_BLOCK io;
    ULONG ea = 0;
    NTSTATUS s = t->a->NtQueryInformationFile(t->in, &io, &ea, sizeof(ea), 7); // FileEaInformation
    if (s < 0) {
        DWORD e = volume_feature(t, 0x00800000, t->a->RtlNtStatusToDosError(s));
        if (e)
            return e;
    }
    if (ea) {
        DWORD e = copy_ea(t, ea);
        if (e)
            return e;
    }
    union {
        FILE_STREAM_INFO align;
        BYTE bytes[128];
    } small;
    BYTE *buf = small.bytes;
    DWORD cap = sizeof(small), err = 0;
    for (;;) {
        if (t->a->GetFileInformationByHandleEx(t->in, FileStreamInfo, buf, cap))
            break;
        err = t->a->GetLastError();
        if (err == ERROR_HANDLE_EOF) {
            err = 0;
            goto done;
        }
        if (err != ERROR_MORE_DATA && err != ERROR_INSUFFICIENT_BUFFER) {
            err = volume_feature(t, FILE_NAMED_STREAMS, err);
            goto done;
        }
        if (cap >= 16u << 20)
            goto done;
        if (buf != small.bytes)
            t->a->VirtualFree(buf, 0, MEM_RELEASE);
        cap *= 2;
        buf = t->a->VirtualAlloc(NULL, cap, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
        if (!buf)
            return ERROR_OUTOFMEMORY;
    }
    err = 0;
    for (DWORD pos = 0;;) {
        FILE_STREAM_INFO *stream = (FILE_STREAM_INFO *)(buf + pos);
        DWORD header = (DWORD)offsetof(FILE_STREAM_INFO, StreamName);
        if (cap - pos < header || stream->StreamNameLength > cap - pos - header) {
            err = ERROR_INVALID_DATA;
            break;
        }
        if (stream->StreamNameLength != 14 || stream->StreamName[0] != ':' ||
            stream->StreamName[1] != ':') {
            if ((err = named_data(t, src, dst, stream)))
                break;
        }
        DWORD next = stream->NextEntryOffset;
        if (!next)
            break;
        if (next < header + stream->StreamNameLength || next > cap - pos || next % 8) {
            err = ERROR_INVALID_DATA;
            break;
        }
        pos += next;
    }
done:
    if (buf != small.bytes)
        t->a->VirtualFree(buf, 0, MEM_RELEASE);
    return err;
}

DWORD deziro_copy(const struct api *a, const WCHAR *src, const WCHAR *dst, BOOL dir,
                  struct progress *p) {
    struct transfer t = {
        a, p, INVALID_HANDLE_VALUE, INVALID_HANDLE_VALUE, NULL, !p->independent && a->NtCopyFileChunk != NULL};
    if (cancelled(&t))
        return ERROR_OPERATION_ABORTED;
    DWORD n, err = open_copy(a, &t.in, src, NULL, FALSE, dir, synchronous, 0);
    if (err)
        return err;
    FILE_BASIC_INFO basic;
    LONGLONG size;
    if ((err = describe(&t, t.in, &basic, &size)))
        goto done;
    DWORD attr = basic.FileAttributes;
    if ((attr & FILE_ATTRIBUTE_REPARSE_POINT) || !!(attr & FILE_ATTRIBUTE_DIRECTORY) != !!dir) {
        err = ERROR_FILE_INVALID;
        goto done;
    }
    if ((err = open_copy(a, &t.out, dst, NULL, p->retain ? 2 : 1, dir, synchronous,
                         attr & FILE_ATTRIBUTE_ENCRYPTED))) {
        t.out = INVALID_HANDLE_VALUE;
        goto done;
    }
    if (attr & FILE_ATTRIBUTE_ENCRYPTED) {
        FILE_BASIC_INFO created;
        if (!a->GetFileInformationByHandleEx(t.out, FileBasicInfo, &created, sizeof(created))) {
            err = a->GetLastError();
            goto done;
        }
        if (!(created.FileAttributes & FILE_ATTRIBUTE_ENCRYPTED)) {
            err = ERROR_ENCRYPTION_FAILED;
            goto done;
        }
    }
    if (attr & FILE_ATTRIBUTE_INTEGRITY_STREAM) {
        struct {
            USHORT checksum, reserved;
            DWORD flags;
        } set;
        struct {
            USHORT checksum, reserved;
            DWORD flags, chunk, cluster;
        } source;
        if (!a->DeviceIoControl(t.in, FSCTL_GET_INTEGRITY_INFORMATION, NULL, 0, &source, sizeof(source),
                                &n, NULL)) {
            err = a->GetLastError();
            goto done;
        }
        if (n != sizeof(source)) {
            err = ERROR_INVALID_DATA;
            goto done;
        }
        set.checksum = source.checksum;
        set.reserved = 0;
        set.flags = source.flags;
        if (!a->DeviceIoControl(t.out, FSCTL_SET_INTEGRITY_INFORMATION, &set, sizeof(set), NULL, 0, &n,
                                NULL)) {
            err = a->GetLastError();
            goto done;
        }
    }
    if (attr & FILE_ATTRIBUTE_COMPRESSED) {
        USHORT format = COMPRESSION_FORMAT_DEFAULT;
        if (!a->DeviceIoControl(t.out, FSCTL_SET_COMPRESSION, &format, sizeof(format), NULL, 0, &n,
                                NULL)) {
            err = a->GetLastError();
            goto done;
        }
    }
    if (!dir) {
        err = data(&t, size, attr);
        if (err)
            goto done;
    }
    if ((err = metadata(&t, src, dst)))
        goto done;
    if (cancelled(&t)) {
        err = ERROR_OPERATION_ABORTED;
        goto done;
    }
    if (!dir && size >= (1LL << 20)) {
        FILE_BASIC_INFO after;
        LONGLONG end;
        if ((err = describe(&t, t.in, &after, &end)))
            goto done;
        if (after.ChangeTime.QuadPart != basic.ChangeTime.QuadPart || end != size) {
            err = ERROR_FILE_INVALID;
            goto done;
        }
    }
    basic.CreationTime.QuadPart = basic.LastAccessTime.QuadPart = 0;
    basic.FileAttributes =
        attr & (FILE_ATTRIBUTE_READONLY | FILE_ATTRIBUTE_HIDDEN | FILE_ATTRIBUTE_SYSTEM |
                FILE_ATTRIBUTE_NOT_CONTENT_INDEXED | FILE_ATTRIBUTE_ARCHIVE);
    if (!dir)
        basic.FileAttributes |= FILE_ATTRIBUTE_ARCHIVE;
    if (!a->SetFileInformationByHandle(t.out, FileBasicInfo, &basic, sizeof(basic)))
        err = a->GetLastError();
done:
    if (t.buffer)
        a->VirtualFree(t.buffer, 0, MEM_RELEASE);
    if (p->retain && t.out != INVALID_HANDLE_VALUE)
        p->owned = t.out;
    else if (t.out != INVALID_HANDLE_VALUE && !a->CloseHandle(t.out) && !err)
        err = a->GetLastError();
    a->CloseHandle(t.in);
    return err;
}

// The staging file and its final name share a directory. A rootless leaf name
// lets NTFS commit the existing open handle without reopening its DOS path.
DWORD deziro_rename(const struct api *a, HANDLE file, const WCHAR *leaf, ULONG characters) {
    if (!characters || characters > 32767)
        return ERROR_INVALID_NAME;
    struct rename_info {
        BOOLEAN replace;
        HANDLE parent;
        ULONG length;
        WCHAR name[1];
    };
    union {
        struct rename_info info;
        BYTE bytes[sizeof(struct rename_info) + 512];
    } local;
    ULONG bytes = characters * sizeof(WCHAR), cap = sizeof(struct rename_info) + bytes;
    struct rename_info *info =
        cap <= sizeof(local) ? &local.info
                             : a->VirtualAlloc(NULL, cap, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
    if (!info)
        return ERROR_OUTOFMEMORY;
    info->replace = FALSE;
    info->parent = NULL;
    info->length = bytes;
    WCHAR *text = (WCHAR *)((BYTE *)info + offsetof(struct rename_info, name));
    for (ULONG i = 0; i < characters; ++i)
        text[i] = leaf[i];
    IO_STATUS_BLOCK io;
    NTSTATUS st = a->set_info(file, &io, info, cap, (FILE_INFORMATION_CLASS)10);
    if (info != &local.info)
        a->VirtualFree(info, 0, MEM_RELEASE);
    return st < 0 ? a->RtlNtStatusToDosError(st) : 0;
}

// Compare locked handles before a cross-volume move releases its source.
// The fixed-width loads compile to SSE2 on amd64 and NEON on arm64.

typedef unsigned char byte_vector __attribute__((ext_vector_type(16)));
static BOOL same_bytes(const BYTE *a, const BYTE *b, DWORD n) {
    DWORD i = 0;
    byte_vector diff = {0};
    for (; n - i >= 16; i += 16) {
        byte_vector left, right;
        __builtin_memcpy(&left, a + i, 16);
        __builtin_memcpy(&right, b + i, 16);
        diff |= left ^ right;
    }
    if (__builtin_reduce_or(diff))
        return FALSE;
    for (; i < n; ++i)
        if (a[i] != b[i])
            return FALSE;
    return TRUE;
}
static DWORD read_block(const struct api *a, HANDLE h, BYTE *buf, DWORD size, DWORD *total) {
    *total = 0;
    while (*total < size) {
        DWORD n;
        if (!a->ReadFile(h, buf + *total, size - *total, &n, NULL))
            return a->GetLastError();
        if (!n)
            break;
        *total += n;
    }
    return 0;
}
DWORD deziro_compare(const struct api *a, HANDLE src, HANDLE dst, BYTE *left, BYTE *right, DWORD size,
                     LONG *cancel) {
    for (;;) {
        if (__atomic_load_n(cancel, __ATOMIC_ACQUIRE))
            return ERROR_OPERATION_ABORTED;
        DWORD n, m, err = read_block(a, src, left, size, &n);
        if (err)
            return err;
        if ((err = read_block(a, dst, right, size, &m)))
            return err;
        if (n != m || !same_bytes(left, right, n))
            return ERROR_CRC;
        if (n < size)
            return 0;
    }
}
