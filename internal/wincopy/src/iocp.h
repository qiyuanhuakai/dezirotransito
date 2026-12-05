// An outstanding slot owns its buffer until its write completion is dequeued.
// All independent streams share the aligned blocks; idle processes retain none.
enum { rw_block = 4u << 20, rw_pool_max = 64, rw_stream_max = 16 };
static const struct shape rw_large_shape = {4, 16u << 20};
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
// A wide stream needs contiguous space per request. Only start a wide lease
// when the shared pool is idle. Charge it in the same 4 MiB units.
static BYTE *try_wide_buffer(const struct api *a, unsigned units) {
    BYTE *buffer = NULL;
    a->AcquireSRWLockExclusive(&rw_lock);
    if (!rw_checked_out) {
        buffer = a->VirtualAlloc(NULL, (SIZE_T)units * rw_block,
                                 MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
        if (buffer) rw_checked_out = units;
    }
    a->ReleaseSRWLockExclusive(&rw_lock);
    return buffer;
}

static void return_blocks(const struct api *a, BYTE **blocks, unsigned n, BYTE *wide) {
    a->AcquireSRWLockExclusive(&rw_lock);
    rw_checked_out -= n;
    if (wide) a->VirtualFree(wide, 0, MEM_RELEASE);
    for (unsigned i = 0; !wide && i < n; ++i) {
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
struct rw_pipe {
    struct transfer *transfer;
    HANDLE in, out, port;
    BYTE **blocks;
    unsigned held;
    LONGLONG credited;
    zero_check check;
    BYTE *wide;
    BOOL narrow_only;
};
// Return only after both handles have completed every request submitted here.
// Consecutive spans can then reuse the same leased memory with a different layout.
static DWORD rw_submit_span(struct rw_pipe *pipe, struct shape shape, LONGLONG start, LONGLONG end,
                     const struct range_page *first) {
    struct transfer *t = pipe->transfer;
    const struct api *a = t->a;
    DWORD err = 0;
    struct rw_slot slots[rw_stream_max];
    unsigned reads = 0, writes = 0, ready = 0;
    DWORD pending_bytes = 0;
    struct range_cursor cursor;
    cursor.page = first;
    cursor.index = 0;
    cursor.pos = start;
    cursor.end = first ? 0 : end;
    unsigned per_block = rw_block / shape.block;
    unsigned capacity = pipe->wide ? (pipe->held * rw_block) / shape.block : pipe->held * per_block;
    unsigned depth = capacity < shape.depth ? capacity : shape.depth;
    t->p->settled = depth;
    t->p->block_mib = shape.block >> 20;
    for (unsigned i = 0; i < depth; ++i) {
        slots[i].phase = rw_free;
        slots[i].data = pipe->wide ? pipe->wide + (SIZE_T)i * shape.block
                                   : pipe->blocks[i / per_block] + (i % per_block) * shape.block;
    }
    unsigned read_limit = (depth + 1) / 2;
    BOOL lend = !first && !t->p->batch && shape.block < rw_block;
    while (cursor.pos < end || reads || ready || writes) {
        if (cancelled(t)) { err = ERROR_OPERATION_ABORTED; break; }
        // Give the oldest ready buffers to the writer first. In a dense span
        // a backlog or the final drain can use otherwise idle read capacity.
        unsigned write_limit = lend && (ready > 1 || cursor.pos == end) ? depth : read_limit;
        while (ready && writes < write_limit) {
            struct rw_slot *s = NULL;
            for (unsigned i = 0; i < depth; ++i)
                if (slots[i].phase == rw_ready && (!s || slots[i].offset < s->offset))
                    s = &slots[i];
            s->phase = rw_writing;
            s->pos = 0;
            if ((err = rw_submit(a, pipe->out, s))) goto drain;
            pending_bytes += s->length;
            --ready;
            ++writes;
            ++t->p->write_ops;
        }
        for (unsigned i = 0; i < depth && cursor.pos < end && reads < read_limit; ++i) {
            struct rw_slot *s = &slots[i];
            if (s->phase != rw_free) continue;
            if (cursor.pos == cursor.end) {
                if ((err = next_extent(t, &cursor, end))) goto drain;
                if (cursor.pos == end) break;
            }
            s->phase = rw_reading;
            s->offset = cursor.pos;
            LONGLONG left = cursor.end - cursor.pos;
            s->length = (DWORD)(left > shape.block ? shape.block : left);
            s->pos = 0;
            if ((err = rw_submit(a, pipe->in, s))) goto drain;
            if (s->length > t->p->peak_request) t->p->peak_request = s->length;
            ++reads;
            pending_bytes += s->length;
            ++t->p->read_ops;
            cursor.pos += s->length;
        }
        if (pending_bytes > t->p->pending_bytes_peak) t->p->pending_bytes_peak = pending_bytes;
        if (reads + writes > t->p->peak) t->p->peak = reads + writes;
        if (!reads && !writes) break; // trailing sparse hole, no packet to wait for
        DWORD bytes = 0;
        ULONG_PTR key;
        OVERLAPPED *op = NULL;
        BOOL ok = a->GetQueuedCompletionStatus(pipe->port, &bytes, &key, &op, 40);
        if (!op) {
            err = a->GetLastError();
            if (err == WAIT_TIMEOUT) { err = 0; continue; }
            break;
        }
        struct rw_slot *s = (struct rw_slot *)op;
        BOOL reading = s->phase == rw_reading;
        if (reading) --reads; else --writes;
        if (!ok) { err = a->GetLastError(); if (!err) err = ERROR_GEN_FAILURE; break; }
        if (!bytes || bytes > s->length - s->pos) {
            err = reading ? ERROR_HANDLE_EOF : ERROR_WRITE_FAULT;
            break;
        }
        pending_bytes -= bytes;
        s->pos += bytes;
        if (s->pos < s->length) {
            if (cancelled(t)) { err = ERROR_OPERATION_ABORTED; break; }
            if ((err = rw_submit(a, reading ? pipe->in : pipe->out, s))) break;
            if (reading) ++reads; else ++writes;
        } else {
            if (reading) {
                // Only a fully read, verified block in a certified-zero target
                // can complete without a write. Other slots use disjoint offsets.
                if (!pipe->check || s->data[0] || !pipe->check(s->data, s->length)) {
                    s->phase = rw_ready;
                    if (++ready > t->p->ready_peak) t->p->ready_peak = ready;
                    continue;
                }
                t->p->zero_bytes += s->length;
            }
            DWORD replay = pipe->credited > s->length ? s->length : (DWORD)pipe->credited;
            pipe->credited -= replay;
            advance(t, s->length - replay);
            s->phase = rw_free;
        }
    }
drain:
    // A failed completion with a lost Win32 error must never publish a
    // partially copied stream. A successful span has no unconsumed work.
    if (!err && (cursor.pos != end || reads || ready || writes))
        err = ERROR_INVALID_DATA;
    if (reads || writes) {
        a->CancelIoEx(pipe->in, NULL);
        a->CancelIoEx(pipe->out, NULL);
        unsigned pending = reads + writes;
        while (pending) {
            DWORD bytes;
            ULONG_PTR key;
            OVERLAPPED *op = NULL;
            a->GetQueuedCompletionStatus(pipe->port, &bytes, &key, &op, INFINITE);
            if (op) --pending;
        }
    }
    return err;
}

static DWORD rw_span(struct rw_pipe *pipe, struct shape shape, LONGLONG start, LONGLONG end,
                     const struct range_page *first) {
    const struct shape narrow = {4, rw_block};
    if (pipe->narrow_only) shape = narrow;
    if (!pipe->wide || (shape.block <= rw_block && shape.depth * shape.block <= 4 * rw_block))
        return rw_submit_span(pipe, shape, start, end, first);

    LONGLONG before = pipe->transfer->p->done, credit = pipe->credited;
    DWORD err = rw_submit_span(pipe, shape, start, end, first);
    if (!rw_fallback(err) && err != ERROR_INVALID_USER_BUFFER) return err;

    // The rejected span has drained. Replay its disjoint writes at the same
    // offsets with smaller requests and suppress progress already reported.
    pipe->credited = credit + (pipe->transfer->p->done - before);
    pipe->narrow_only = TRUE;
    return rw_submit_span(pipe, narrow, start, end, first);
}

static DWORD rw_timed_span(struct rw_pipe *pipe, struct shape shape, LONGLONG *at,
                           LONGLONG bytes, LONGLONG *ticks) {
    const struct api *a = pipe->transfer->a;
    LARGE_INTEGER begin, end;
    a->QueryPerformanceCounter(&begin);
    DWORD err = rw_span(pipe, shape, *at, *at + bytes, NULL);
    a->QueryPerformanceCounter(&end);
    *ticks = end.QuadPart - begin.QuadPart;
    if (!err) *at += bytes;
    return err;
}
static BOOL rw_faster(LONGLONG candidate, LONGLONG reference) {
    return candidate > 0 && candidate < reference - reference / 16;
}
static DWORD rw_adaptive(struct rw_pipe *pipe, LONGLONG length) {
    struct shape shapes[2] = {{4, rw_block}, {8, rw_block / 2}};
    LONGLONG sample = 32LL << 20, window = 512LL << 20;
    LONGLONG at = 16LL << 20, ticks[2] = {0, 0};
    if (pipe->wide) {
        shapes[1] = rw_large_shape;
        // Touch the whole lease with useful data before either timed mode.
        at = (LONGLONG)shapes[1].depth * shapes[1].block;
        sample = 2 * at;
        window = 1LL << 30;
    }
    DWORD err = rw_span(pipe, shapes[pipe->wide != NULL], 0, at, NULL);
    // Equal amounts of file data in ABBA order, after an untimed warm-up.
    for (unsigned i = 0; !err && !pipe->narrow_only && i < 4; ++i) {
        unsigned wide = i == 1 || i == 2;
        LONGLONG elapsed;
        err = rw_timed_span(pipe, shapes[wide], &at, sample, &elapsed);
        ticks[wide] += elapsed;
    }
    unsigned mode = rw_faster(ticks[1], ticks[0]);
    LONGLONG reference = ticks[mode]; // ticks per two samples
    while (!err && !pipe->narrow_only && length - at >= 2 * window) {
        LONGLONG elapsed;
        err = rw_timed_span(pipe, shapes[mode], &at, window, &elapsed);
        if (err) break;
        LONGLONG observed = elapsed / (window / (2 * sample));
        if (reference > 0 && observed > reference + reference / 4) {
            // Startup throughput may no longer reflect storage contention.
            // Challenge on real data before switching; a slow device alone
            // is insufficient reason to change shape.
            err = rw_timed_span(pipe, shapes[1 - mode], &at, 2 * sample, &elapsed);
            if (err) break;
            ++pipe->transfer->p->rechecks;
            if (rw_faster(elapsed, observed)) {
                mode = 1 - mode;
                observed = elapsed;
                ++pipe->transfer->p->switches;
            }
            reference = observed;
        } else {
            reference += (observed - reference) / 4;
        }
    }
    return err ? err : rw_span(pipe, shapes[mode], at, length, NULL);
}

static DWORD rw_stream(struct transfer *t, LONGLONG length, BOOL direct, BOOL local, LONGLONG credited,
                       const struct range_page *first, zero_check check) {
    const struct api *a = t->a;
    HANDLE in = NULL, out = NULL, port = NULL;
    BYTE *blocks[rw_stream_max];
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
        if (check || t->p->batch || length < (256LL << 20)) {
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
    BYTE *wide = NULL;
    unsigned held = 0;
    struct shape expanded = {0, 0};
    if (direct && t->p->adaptive && length >= (8LL << 30))
        expanded = rw_large_shape;
    // Explicit shapes are supplied by the independent-engine benchmark.
    if (direct && t->p->request_mib >= 4 && t->p->request_mib <= 64 &&
        t->p->requested >= 2 && t->p->requested <= rw_stream_max &&
        (t->p->request_mib & (t->p->request_mib - 1)) == 0)
        expanded = (struct shape){t->p->requested, t->p->request_mib << 20};
    unsigned units = expanded.depth * (expanded.block / rw_block);
    if (units && units <= rw_pool_max && (wide = try_wide_buffer(a, units))) {
        held = units;
        want = expanded.depth;
        chunk = expanded.block;
    }
    if (!wide) held = borrow_blocks(t, blocks, (want + per_block - 1) / per_block);
    if (!held) {
        err = cancelled(t) ? ERROR_OPERATION_ABORTED : ERROR_OUTOFMEMORY;
        goto done;
    }
    if (t->p->pool_peak < held)
        t->p->pool_peak = held;
    struct rw_pipe pipe = {t, in, out, port, blocks, held, credited, check, wide, FALSE};
    struct shape chosen = {want, chunk};
    if (direct && t->p->adaptive && !t->p->request_mib && length >= (2LL << 30) &&
        (wide || (length < (8LL << 30) && held == 4)))
        err = rw_adaptive(&pipe, length);
    else
        err = rw_span(&pipe, chosen, 0, length, first);
    return_blocks(a, blocks, held, wide);
done:
    if (port) a->CloseHandle(port);
    if (out && out != INVALID_HANDLE_VALUE) a->CloseHandle(out);
    a->CloseHandle(in);
    return err;
}
