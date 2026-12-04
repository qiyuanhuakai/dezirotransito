// Build: gcc -O3 -municode copy.c -o copy-bench.exe
#define WIN32_LEAN_AND_MEAN
#define _WIN32_WINNT 0x0A00
#include <windows.h>
#include <stdio.h>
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

int wmain(int argc, wchar_t **argv) {
    if (argc != 4) {
        fputs("Usage: copy-bench copyfile2|c1m|c8m SOURCE NEW_DESTINATION\n", stderr);
        return 2;
    }
    BOOL native = wcscmp(argv[1], L"copyfile2") == 0;
    DWORD capacity = wcscmp(argv[1], L"c1m") == 0 ? 1u << 20 :
                     wcscmp(argv[1], L"c8m") == 0 ? 8u << 20 : 0;
    if (!native && !capacity) return 2;

    LARGE_INTEGER freq, start, copied, flushed;
    QueryPerformanceFrequency(&freq);
    QueryPerformanceCounter(&start);
    if (native) {
        COPYFILE2_EXTENDED_PARAMETERS flags = {0};
        flags.dwSize = sizeof(flags);
        flags.dwCopyFlags = COPY_FILE_FAIL_IF_EXISTS;
        HRESULT hr = CopyFile2(argv[2], argv[3], &flags);
        if (FAILED(hr)) {
            fprintf(stderr, "CopyFile2 failed: 0x%08lx\n", (unsigned long)hr);
            return 1;
        }
    } else if (!buffered_copy(argv[2], argv[3], capacity)) {
        fprintf(stderr, "C copy failed: %lu\n", GetLastError());
        return 1;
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
