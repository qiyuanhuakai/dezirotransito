// An outstanding slot owns its buffer until its write completion is dequeued.
// All independent streams share the aligned blocks; idle processes retain none.
enum { rw_block = 4u << 20, rw_pool_max = 64, rw_stream_max = 16 };
static SRWLOCK rw_lock;
static CONDITION_VARIABLE rw_available;
static void *rw_idle;
static unsigned rw_checked_out;

static unsigned borrow_blocks(struct transfer *t, BYTE **blocks, unsigned want) {
    const struct api *a = t->a;
    unsigned n = 0;
    a->AcquireSRWLockExclusive(&rw_lock);
    while (rw_checked_out == rw_pool_max && !cancelled(t))
        a->SleepConditionVariableSRW(&rw_available, &rw_lock, 40, 0);
    while (!cancelled(t) && n < want && rw_checked_out < rw_pool_max) {
        void *p = rw_idle;
        if (p)
            rw_idle = *(void **)p;
        else
            p = a->VirtualAlloc(NULL, rw_block, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
        if (!p)
            break;
        blocks[n++] = p;
        ++rw_checked_out;
    }
    a->ReleaseSRWLockExclusive(&rw_lock);
    return n;
}
static void return_blocks(const struct api *a, BYTE **blocks, unsigned n) {
    a->AcquireSRWLockExclusive(&rw_lock);
    rw_checked_out -= n;
    for (unsigned i = 0; i < n; ++i) {
        *(void **)blocks[i] = rw_idle;
        rw_idle = blocks[i];
    }
    while (!rw_checked_out && rw_idle) {
        void *p = rw_idle;
        rw_idle = *(void **)p;
        a->VirtualFree(p, 0, MEM_RELEASE);
    }
    a->WakeAllConditionVariable(&rw_available);
    a->ReleaseSRWLockExclusive(&rw_lock);
}

enum rw_phase { rw_free, rw_reading, rw_ready, rw_writing };
struct rw_slot {
    OVERLAPPED op; // also the completion packet identity
    BYTE *data;
    LONGLONG offset;
    DWORD length, pos;
    enum rw_phase phase;
};
static DWORD rw_submit(const struct api *a, HANDLE h, struct rw_slot *s) {
    LONGLONG at = s->offset + s->pos;
    s->op.Internal = s->op.InternalHigh = 0;
    s->op.Offset = (DWORD)at;
    s->op.OffsetHigh = (DWORD)(at >> 32);
    s->op.hEvent = NULL;
    DWORD n = s->length - s->pos;
    BOOL ok = s->phase == rw_reading
        ? a->ReadFile(h, s->data + s->pos, n, NULL, &s->op)
        : a->WriteFile(h, s->data + s->pos, n, NULL, &s->op);
    if (ok)
        return 0; // synchronous success also posts a packet
    DWORD err = a->GetLastError();
    return err == ERROR_IO_PENDING ? 0 : err;
}

static BOOL rw_fallback(DWORD err) {
    return unavailable(err) || err == ERROR_OUTOFMEMORY || err == ERROR_NOT_ENOUGH_MEMORY ||
           err == ERROR_NO_SYSTEM_RESOURCES || err == ERROR_NOT_ENOUGH_QUOTA;
}
static DWORD rw_stream(struct transfer *t, LONGLONG length, BOOL direct, BOOL local, LONGLONG credited,
                       const struct range_page *first) {
    const struct api *a = t->a;
    HANDLE in = NULL, out = NULL, port = NULL;
    BYTE *blocks[rw_stream_max];
    struct rw_slot slots[rw_stream_max];
    unsigned reads = 0, writes = 0, ready = 0;
    struct range_cursor cursor;
    cursor.page = first;
    cursor.index = 0;
    cursor.pos = 0;
    cursor.end = first ? 0 : length;
    DWORD err = open_copy(a, &in, NULL, t->in, FALSE, FALSE, asynchronous, 0);
    if (err)
        return err;
    err = open_copy(a, &out, NULL, t->out, TRUE, FALSE, direct ? unbuffered_async : asynchronous, 0);
    if (err) {
        a->CloseHandle(in);
        return err;
    }
    port = a->CreateIoCompletionPort(in, NULL, 1, 1);
    if (!port || !a->CreateIoCompletionPort(out, port, 2, 1)) {
        err = a->GetLastError();
        goto done;
    }
    // Subdivide a shared allocation for short streams and fragmented extents.
    DWORD chunk = rw_block;
    unsigned want = t->p->batch ? 4 : rw_stream_max;
    if (local) {
        want = 4;
        if (t->p->batch || length < (256LL << 20)) {
            chunk = 1u << 20;
            if (!t->p->batch) want = 8;
        }
        if (first && first->count) {
            DWORD i = 0;
            while (i < first->count && first->ranges[i].Length.QuadPart <= (256 << 10))
                ++i;
            if (i == first->count) {
                chunk = 256u << 10;
                want = t->p->batch ? 4 : rw_stream_max;
            }
        }
    }
    unsigned per_block = rw_block / chunk;
    if (length < (LONGLONG)want * chunk)
        want = (unsigned)((length + chunk - 1) / chunk);
    unsigned held = borrow_blocks(t, blocks, (want + per_block - 1) / per_block);
    if (!held) {
        err = cancelled(t) ? ERROR_OPERATION_ABORTED : ERROR_OUTOFMEMORY;
        goto done;
    }
    if (t->p->pool_peak < held)
        t->p->pool_peak = held;
    unsigned depth = held * per_block < want ? held * per_block : want;
    for (unsigned i = 0; i < depth; ++i) {
        slots[i].phase = rw_free;
        slots[i].data = blocks[i / per_block] + (i % per_block) * chunk;
    }
    unsigned read_limit = (depth + 1) / 2, write_limit = (depth + 1) / 2;
    while (cursor.pos < length || reads || ready || writes) {
        if (cancelled(t)) { err = ERROR_OPERATION_ABORTED; break; }
        // Oldest ready offsets get write slots first. Pending writes and
        // completed reads both hold blocks, which bounds read-ahead.
        while (ready && writes < write_limit) {
            struct rw_slot *s = NULL;
            for (unsigned i = 0; i < depth; ++i)
                if (slots[i].phase == rw_ready && (!s || slots[i].offset < s->offset))
                    s = &slots[i];
            s->phase = rw_writing;
            s->pos = 0;
            if ((err = rw_submit(a, out, s))) goto drain;
            --ready;
            ++writes;
            ++t->p->write_ops;
        }
        for (unsigned i = 0; i < depth && cursor.pos < length && reads < read_limit; ++i) {
            struct rw_slot *s = &slots[i];
            if (s->phase != rw_free) continue;
            if (cursor.pos == cursor.end) {
                if ((err = next_extent(t, &cursor, length))) goto drain;
                if (cursor.pos == length) break;
            }
            s->phase = rw_reading;
            s->offset = cursor.pos;
            LONGLONG left = cursor.end - cursor.pos;
            s->length = (DWORD)(left > chunk ? chunk : left);
            s->pos = 0;
            if ((err = rw_submit(a, in, s))) goto drain;
            ++reads;
            ++t->p->read_ops;
            cursor.pos += s->length;
        }
        if (!reads && !writes) break; // trailing sparse hole, no packet to wait for
        DWORD bytes = 0;
        ULONG_PTR key;
        OVERLAPPED *op = NULL;
        BOOL ok = a->GetQueuedCompletionStatus(port, &bytes, &key, &op, 40);
        if (!op) {
            err = a->GetLastError();
            if (err == WAIT_TIMEOUT) { err = 0; continue; }
            break;
        }
        struct rw_slot *s = (struct rw_slot *)op;
        BOOL reading = s->phase == rw_reading;
        if (reading) --reads; else --writes;
        if (!ok) { err = a->GetLastError(); break; }
        if (!bytes || bytes > s->length - s->pos) {
            err = reading ? ERROR_HANDLE_EOF : ERROR_WRITE_FAULT;
            break;
        }
        s->pos += bytes;
        if (s->pos < s->length) {
            if (cancelled(t)) { err = ERROR_OPERATION_ABORTED; break; }
            if ((err = rw_submit(a, reading ? in : out, s))) break;
            if (reading) ++reads; else ++writes;
        } else if (reading) {
            s->phase = rw_ready;
            if (++ready > t->p->ready_peak) t->p->ready_peak = ready;
        } else {
            DWORD replay = credited > s->length ? s->length : (DWORD)credited;
            credited -= replay;
            advance(t, s->length - replay);
            s->phase = rw_free;
        }
    }
drain:
    if (reads || writes) {
        a->CancelIoEx(in, NULL);
        a->CancelIoEx(out, NULL);
        unsigned pending = reads + writes;
        while (pending) {
            DWORD bytes;
            ULONG_PTR key;
            OVERLAPPED *op = NULL;
            a->GetQueuedCompletionStatus(port, &bytes, &key, &op, INFINITE);
            if (op) --pending;
        }
    }
    return_blocks(a, blocks, held);
done:
    if (port) a->CloseHandle(port);
    if (out && out != INVALID_HANDLE_VALUE) a->CloseHandle(out);
    a->CloseHandle(in);
    return err;
}
