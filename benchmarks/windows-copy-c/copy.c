// Build: gcc -O3 -municode copy.c -o copy-bench.exe
#define WIN32_LEAN_AND_MEAN
#define _WIN32_WINNT 0x0A00
#include <windows.h>
#include <stdio.h>
#include <stddef.h>
#include <wchar.h>

static BOOL buffered_copy(LPCWSTR src, LPCWSTR dest, DWORD capacity) {
    HANDLE in = CreateFileW(src, GENERIC_READ, FILE_SHARE_READ, NULL,
                            OPEN_EXISTING, FILE_FLAG_SEQUENTIAL_SCAN, NULL);
    if (in == INVALID_HANDLE_VALUE) return FALSE;
    HANDLE out = CreateFileW(dest, GENERIC_WRITE, 0, NULL,
                             CREATE_NEW, FILE_ATTRIBUTE_NORMAL, NULL);
    if (out == INVALID_HANDLE_VALUE) {
        CloseHandle(in);
        return FALSE;
    }
    BYTE *buffer = VirtualAlloc(NULL, capacity, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
    BOOL ok = buffer != NULL;
    DWORD size;
    while (ok) {
        ok = ReadFile(in, buffer, capacity, &size, NULL);
        if (!ok || size == 0) break;
        DWORD offset = 0;
        while (offset < size) {
            DWORD written;
            ok = WriteFile(out, buffer + offset, size - offset, &written, NULL);
            if (!ok || written == 0) {
                ok = FALSE;
                break;
            }
            offset += written;
        }
    }
    DWORD err = GetLastError();
    if (buffer != NULL) VirtualFree(buffer, 0, MEM_RELEASE);
    CloseHandle(out);
    CloseHandle(in);
    SetLastError(err);
    return ok;
}


typedef struct {
    BYTE *buffer;
    OVERLAPPED read, write;
    DWORD wanted;
    BOOL reading, writing;
} copy_slot;

static BOOL queue_io(HANDLE file, BOOL writing, OVERLAPPED *op, BYTE *buffer,
                     DWORD count, ULONGLONG offset) {
    op->Offset = (DWORD)offset;
    op->OffsetHigh = (DWORD)(offset >> 32);
    ResetEvent(op->hEvent);
    BOOL ok = writing ? WriteFile(file, buffer, count, NULL, op)
                      : ReadFile(file, buffer, count, NULL, op);
    return ok || GetLastError() == ERROR_IO_PENDING;
}

static BOOL finish_io(HANDLE file, OVERLAPPED *op, DWORD expected) {
    DWORD done = 0;
    if (!GetOverlappedResult(file, op, &done, TRUE)) return FALSE;
    if (done == expected) return TRUE;
    SetLastError(ERROR_HANDLE_EOF);
    return FALSE;
}

/* Fixed-size pipeline for the local-volume benchmark. Unbuffered mode
   accepts 4 KiB-aligned fixture sizes; buffered mode also handles tails. */
static BOOL overlapped_copy(LPCWSTR src, LPCWSTR dest, DWORD capacity,
                           unsigned depth, BOOL direct) {
    const DWORD flags = FILE_FLAG_OVERLAPPED | (direct ? FILE_FLAG_NO_BUFFERING : 0);
    HANDLE in = CreateFileW(src, GENERIC_READ, FILE_SHARE_READ, NULL,
                            OPEN_EXISTING, flags | FILE_FLAG_SEQUENTIAL_SCAN, NULL);
    if (in == INVALID_HANDLE_VALUE) return FALSE;
    HANDLE out = INVALID_HANDLE_VALUE;
    copy_slot slots[16] = {0};
    LARGE_INTEGER length;
    BOOL ok = FALSE;
    if (!GetFileSizeEx(in, &length)) goto cleanup;
    if (direct && (length.QuadPart % 4096) != 0) {
        SetLastError(ERROR_INVALID_PARAMETER);
        goto cleanup;
    }
    out = CreateFileW(dest, GENERIC_WRITE, 0, NULL, CREATE_NEW, flags, NULL);
    if (out == INVALID_HANDLE_VALUE) goto cleanup;
    if (!SetFilePointerEx(out, length, NULL, FILE_BEGIN) || !SetEndOfFile(out)) goto cleanup;

    ULONGLONG total = (ULONGLONG)length.QuadPart;
    ULONGLONG next = 0;
    for (unsigned i = 0; i < depth; ++i) {
        copy_slot *slot = &slots[i];
        slot->buffer = VirtualAlloc(NULL, capacity, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
        slot->read.hEvent = CreateEventW(NULL, TRUE, FALSE, NULL);
        slot->write.hEvent = CreateEventW(NULL, TRUE, FALSE, NULL);
        if (!slot->buffer || !slot->read.hEvent || !slot->write.hEvent) goto cleanup;
        if (next >= total) continue;
        slot->wanted = (DWORD)((total - next < capacity) ? total - next : capacity);
        if (!queue_io(in, FALSE, &slot->read, slot->buffer, slot->wanted, next)) goto cleanup;
        slot->reading = TRUE;
        next += slot->wanted;
    }

    for (ULONGLONG offset = 0, block = 0; offset < total; ++block) {
        copy_slot *slot = &slots[block % depth];
        /* Wait for the previous write before recycling this buffer. */
        if (slot->writing) {
            if (!finish_io(out, &slot->write, slot->wanted)) goto cleanup;
            slot->writing = FALSE;
            slot->wanted = (DWORD)((total - next < capacity) ? total - next : capacity);
            if (!queue_io(in, FALSE, &slot->read, slot->buffer, slot->wanted, next)) goto cleanup;
            slot->reading = TRUE;
            next += slot->wanted;
        }
        if (!finish_io(in, &slot->read, slot->wanted)) goto cleanup;
        slot->reading = FALSE;
        if (!queue_io(out, TRUE, &slot->write, slot->buffer, slot->wanted, offset)) goto cleanup;
        slot->writing = TRUE;
        offset += slot->wanted;
    }
    for (unsigned i = 0; i < depth; ++i) {
        copy_slot *slot = &slots[i];
        if (slot->writing && !finish_io(out, &slot->write, slot->wanted)) goto cleanup;
        slot->writing = FALSE;
    }
    ok = TRUE;

cleanup: {
    const DWORD error = GetLastError();
    if (!ok) {
        CancelIoEx(in, NULL);
        if (out != INVALID_HANDLE_VALUE) CancelIoEx(out, NULL);
    }
    DWORD unused;
    for (unsigned i = 0; i < depth; ++i) {
        copy_slot *slot = &slots[i];
        if (slot->reading) GetOverlappedResult(in, &slot->read, &unused, TRUE);
        if (slot->writing) GetOverlappedResult(out, &slot->write, &unused, TRUE);
        if (slot->read.hEvent) CloseHandle(slot->read.hEvent);
        if (slot->write.hEvent) CloseHandle(slot->write.hEvent);
        if (slot->buffer) VirtualFree(slot->buffer, 0, MEM_RELEASE);
    }
    if (out != INVALID_HANDLE_VALUE) CloseHandle(out);
    CloseHandle(in);
    SetLastError(error);
    return ok;
}}
typedef struct {
    OVERLAPPED op;
    BYTE *buffer;
    ULONGLONG offset;
    DWORD count;
    BOOL writing;
} port_slot;

static BOOL submit(HANDLE file, port_slot *slot) {
    ZeroMemory(&slot->op, sizeof(slot->op));
    slot->op.Offset = (DWORD)slot->offset;
    slot->op.OffsetHigh = (DWORD)(slot->offset >> 32);
    BOOL ok = slot->writing ? WriteFile(file, slot->buffer, slot->count, NULL, &slot->op)
                            : ReadFile(file, slot->buffer, slot->count, NULL, &slot->op);
    return ok || GetLastError() == ERROR_IO_PENDING;
}

/* Reissue a read as soon as that slot's write completes. Each in-flight
   operation owns its buffer until the completion packet is consumed. */
static BOOL completion_copy(LPCWSTR src, LPCWSTR dest, DWORD capacity,
                            unsigned depth, BOOL direct) {
    DWORD flags = FILE_FLAG_OVERLAPPED | (direct ? FILE_FLAG_NO_BUFFERING : 0);
    HANDLE in = CreateFileW(src, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING,
                            flags | FILE_FLAG_SEQUENTIAL_SCAN, NULL);
    if (in == INVALID_HANDLE_VALUE) return FALSE;
    HANDLE out = INVALID_HANDLE_VALUE;
    HANDLE port = NULL;
    port_slot slots[16] = {0};
    unsigned pending = 0;
    BOOL ok = FALSE;
    LARGE_INTEGER length;
    if (!GetFileSizeEx(in, &length)) goto cleanup;
    if (direct && length.QuadPart % 4096 != 0) {
        SetLastError(ERROR_INVALID_PARAMETER);
        goto cleanup;
    }
    out = CreateFileW(dest, GENERIC_WRITE, 0, NULL, CREATE_NEW, flags, NULL);
    if (out == INVALID_HANDLE_VALUE) goto cleanup;
    if (!SetFilePointerEx(out, length, NULL, FILE_BEGIN) || !SetEndOfFile(out)) goto cleanup;
    port = CreateIoCompletionPort(in, NULL, 0, 1);
    if (!port || !CreateIoCompletionPort(out, port, 0, 0)) goto cleanup;

    ULONGLONG total = (ULONGLONG)length.QuadPart;
    ULONGLONG next = 0;
    for (unsigned i = 0; i < depth && next < total; ++i) {
        port_slot *slot = &slots[i];
        slot->buffer = VirtualAlloc(NULL, capacity, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
        if (!slot->buffer) goto cleanup;
        slot->offset = next;
        slot->count = (DWORD)((total - next < capacity) ? total - next : capacity);
        if (!submit(in, slot)) goto cleanup;
        ++pending;
        next += slot->count;
    }
    while (pending) {
        DWORD count;
        ULONG_PTR key;
        OVERLAPPED *op;
        BOOL completed = GetQueuedCompletionStatus(port, &count, &key, &op, INFINITE);
        if (op) --pending;
        if (!completed) goto cleanup;
        port_slot *slot = (port_slot *)((BYTE *)op - offsetof(port_slot, op));
        if (count != slot->count) {
            SetLastError(ERROR_HANDLE_EOF);
            goto cleanup;
        }
        if (!slot->writing) {
            slot->writing = TRUE;
            if (!submit(out, slot)) goto cleanup;
            ++pending;
        } else if (next < total) {
            slot->writing = FALSE;
            slot->offset = next;
            slot->count = (DWORD)((total - next < capacity) ? total - next : capacity);
            if (!submit(in, slot)) goto cleanup;
            ++pending;
            next += slot->count;
        }
    }
    ok = TRUE;
cleanup: {
    DWORD error = GetLastError();
    if (pending) {
        CancelIoEx(in, NULL);
        CancelIoEx(out, NULL);
        while (pending) {
            DWORD count;
            ULONG_PTR key;
            OVERLAPPED *op;
            GetQueuedCompletionStatus(port, &count, &key, &op, INFINITE);
            if (op) --pending;
        }
    }
    for (unsigned i = 0; i < depth; ++i) {
        if (slots[i].buffer) VirtualFree(slots[i].buffer, 0, MEM_RELEASE);
    }
    if (port) CloseHandle(port);
    if (out != INVALID_HANDLE_VALUE) CloseHandle(out);
    CloseHandle(in);
    SetLastError(error);
    return ok;
}}
int wmain(int argc, wchar_t **argv) {
    if (argc != 4) {
        fputs("Usage: copy-bench METHOD SOURCE NEW_DESTINATION\n", stderr);
        return 2;
    }
    BOOL native_direct = wcscmp(argv[1], L"copyfile2-direct") == 0;
    BOOL native = native_direct || wcscmp(argv[1], L"copyfile2") == 0;
    DWORD capacity = wcscmp(argv[1], L"c1m") == 0 ? 1u << 20 :
                     wcscmp(argv[1], L"c8m") == 0 ? 8u << 20 : 0;
    unsigned depth = 0;
    BOOL direct = FALSE;
    if (wcscmp(argv[1], L"async1") == 0) { depth = 4; capacity = 1u << 20; }
    if (wcscmp(argv[1], L"async4") == 0) { depth = 8; capacity = 4u << 20; }
    if (wcscmp(argv[1], L"direct1") == 0) { depth = 4; capacity = 1u << 20; direct = TRUE; }
    if (wcscmp(argv[1], L"direct4") == 0) { depth = 8; capacity = 4u << 20; direct = TRUE; }
    if (wcscmp(argv[1], L"direct16") == 0) { depth = 4; capacity = 16u << 20; direct = TRUE; }
    static const struct {
        const wchar_t *name;
        unsigned mib, depth;
        BOOL unbuffered;
    } port_cases[] = {
        {L"port4", 4, 8, FALSE},
        {L"port4-direct", 4, 8, TRUE},
        {L"port16-direct-q2", 16, 2, TRUE},
        {L"port16-direct-q4", 16, 4, TRUE},
        {L"port16-direct-q8", 16, 8, TRUE},
        {L"port32-direct", 32, 4, TRUE},
    };
    BOOL completion = FALSE;
    for (unsigned i = 0; i < sizeof(port_cases) / sizeof(port_cases[0]); ++i) {
        if (wcscmp(argv[1], port_cases[i].name) == 0) {
            capacity = port_cases[i].mib << 20;
            depth = port_cases[i].depth;
            direct = port_cases[i].unbuffered;
            completion = TRUE;
            break;
        }
    }
    if (!native && !capacity) return 2;

    LARGE_INTEGER freq, start, copied, flushed;
    QueryPerformanceFrequency(&freq);
    QueryPerformanceCounter(&start);
    if (native) {
        COPYFILE2_EXTENDED_PARAMETERS flags = {0};
        flags.dwSize = sizeof(flags);
        flags.dwCopyFlags = COPY_FILE_FAIL_IF_EXISTS | (native_direct ? COPY_FILE_NO_BUFFERING : 0);
        HRESULT hr = CopyFile2(argv[2], argv[3], &flags);
        if (FAILED(hr)) {
            fprintf(stderr, "CopyFile2 failed: 0x%08lx\n", (unsigned long)hr);
            return 1;
        }
    } else {
        BOOL ok;
        if (completion) {
            ok = completion_copy(argv[2], argv[3], capacity, depth, direct);
        } else if (depth) {
            ok = overlapped_copy(argv[2], argv[3], capacity, depth, direct);
        } else {
            ok = buffered_copy(argv[2], argv[3], capacity);
        }
        if (!ok) {
            fprintf(stderr, "C copy failed: %lu\n", GetLastError());
            return 1;
        }
    }
    QueryPerformanceCounter(&copied);

    HANDLE out = CreateFileW(argv[3], GENERIC_WRITE, 0, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (out == INVALID_HANDLE_VALUE) return 1;
    BOOL ok = FlushFileBuffers(out);
    CloseHandle(out);
    if (!ok) return 1;
    QueryPerformanceCounter(&flushed);
    printf("%.3f,%.3f\n", (copied.QuadPart - start.QuadPart) * 1000.0 / freq.QuadPart,
           (flushed.QuadPart - start.QuadPart) * 1000.0 / freq.QuadPart);
    return 0;
}
