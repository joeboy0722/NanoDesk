#include <windows.h>
#include <ole2.h>
#include <shlobj.h>
#include <algorithm>
#include <cstring>
#include <memory>
#include <new>
#include <string>
#include <vector>
#include <atomic>
#include <mutex>

extern "C" int ND_ReadClipboardFile(uintptr_t, int, long long, void *, int);
extern "C" void ND_ReleaseClipboardFiles(uintptr_t);

struct VirtualItem {
    std::wstring name;
    long long size;
    bool directory;
};

struct VirtualFiles {
    uintptr_t token = 0;
    std::vector<VirtualItem> items;
    std::vector<std::pair<CLIPFORMAT, std::vector<char>>> formats;
    ~VirtualFiles() { if (token) ND_ReleaseClipboardFiles(token); }
};

struct StreamApartment {
 std::shared_ptr<void> stop{CreateEventW(nullptr,TRUE,FALSE,nullptr),CloseHandle};
 ~StreamApartment(){if(stop)SetEvent(stop.get());}
};
class FileStream final : public IStream {
    std::atomic<ULONG> refs{1};
    std::mutex positionMutex;
    std::shared_ptr<StreamApartment> apartment;
    std::shared_ptr<VirtualFiles> files;
    int index;
    long long position = 0;
public:
    FileStream(std::shared_ptr<VirtualFiles> files, int index,std::shared_ptr<StreamApartment> apartment) : apartment(std::move(apartment)),files(std::move(files)), index(index) {}
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID iid, void **object) override {
        if (!object) return E_POINTER;
        *object = nullptr;
        if (iid != IID_IUnknown && iid != IID_ISequentialStream && iid != IID_IStream) return E_NOINTERFACE;
        *object = static_cast<IStream *>(this);
        AddRef();
        return S_OK;
    }
    ULONG STDMETHODCALLTYPE AddRef() override { return ++refs; }
    ULONG STDMETHODCALLTYPE Release() override {
        const auto count = --refs;
        if (!count) delete this;
        return count;
    }
    HRESULT STDMETHODCALLTYPE Read(void *buffer, ULONG count, ULONG *read) override {
 std::lock_guard<std::mutex> lock(positionMutex);
        if (read) *read = 0;
        if (!buffer && count) return STG_E_INVALIDPOINTER;
        auto remaining = std::max(0LL, files->items[index].size - position);
        auto requested = static_cast<ULONG>(std::min<long long>(count, remaining));
        ULONG done = 0;
        while (done < requested) {
            int chunk = static_cast<int>(std::min<ULONG>(requested - done, 65536));
            int result = ND_ReadClipboardFile(files->token, index, position, static_cast<char *>(buffer) + done, chunk);
            if (result <= 0 || result > chunk) return STG_E_READFAULT;
            done += result;
            position += result;
            if (read) *read = done;
        }
        return done == count ? S_OK : S_FALSE;
    }
    HRESULT STDMETHODCALLTYPE Seek(LARGE_INTEGER offset, DWORD origin, ULARGE_INTEGER *result) override {
 std::lock_guard<std::mutex> lock(positionMutex);
        long long base = 0;
        if (origin == STREAM_SEEK_CUR) base = position;
        else if (origin == STREAM_SEEK_END) base = files->items[index].size;
        else if (origin != STREAM_SEEK_SET) return STG_E_INVALIDFUNCTION;
        if (offset.QuadPart < -base || offset.QuadPart > LLONG_MAX - base) return STG_E_INVALIDFUNCTION;
        position = base + offset.QuadPart;
        if (result) result->QuadPart = position;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE Stat(STATSTG *stat, DWORD) override {
        if (!stat) return E_POINTER;
        *stat = {};
        stat->type = STGTY_STREAM;
        stat->cbSize.QuadPart = files->items[index].size;
        stat->grfMode = STGM_READ;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE Clone(IStream **stream) override {
 std::lock_guard<std::mutex> lock(positionMutex);
        if (!stream) return E_POINTER;
        auto copy = new (std::nothrow) FileStream(files, index,apartment);
        if (!copy) return E_OUTOFMEMORY;
        copy->position = position;
        *stream = copy;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE CopyTo(IStream *target, ULARGE_INTEGER size, ULARGE_INTEGER *read, ULARGE_INTEGER *written) override {
        if (!target) return E_POINTER;
        if (read) read->QuadPart = 0;
        if (written) written->QuadPart = 0;
        char buffer[65536];
        while (size.QuadPart) {
            ULONG n = 0, out = 0;
            auto hr = Read(buffer, static_cast<ULONG>(std::min<ULONGLONG>(size.QuadPart, sizeof(buffer))), &n);
            if (read) read->QuadPart += n;
            if (FAILED(hr)) return hr;
            if (!n) return S_OK;
            hr = target->Write(buffer, n, &out);
            if (written) written->QuadPart += out;
            if (FAILED(hr)) return hr;
            if (out != n) return STG_E_MEDIUMFULL;
            size.QuadPart -= n;
        }
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE Write(const void *, ULONG, ULONG *) override { return STG_E_ACCESSDENIED; }
    HRESULT STDMETHODCALLTYPE SetSize(ULARGE_INTEGER) override { return STG_E_ACCESSDENIED; }
    HRESULT STDMETHODCALLTYPE Commit(DWORD) override { return S_OK; }
    HRESULT STDMETHODCALLTYPE Revert() override { return STG_E_INVALIDFUNCTION; }
    HRESULT STDMETHODCALLTYPE LockRegion(ULARGE_INTEGER, ULARGE_INTEGER, DWORD) override { return STG_E_INVALIDFUNCTION; }
    HRESULT STDMETHODCALLTYPE UnlockRegion(ULARGE_INTEGER, ULARGE_INTEGER, DWORD) override { return STG_E_INVALIDFUNCTION; }
};

// 串流物件由 MTA 執行緒持有，避免 Explorer 的網路讀取阻塞 App 的 STA 視窗執行緒。
// 維持該 apartment 存活直到最後一個 stream/clone 釋放參考；剪貼簿物件本身仍為 STA。
struct FileStreamWorkerArgs {
    std::shared_ptr<VirtualFiles> files;
    int index;
    std::shared_ptr<StreamApartment> apartment;
    std::shared_ptr<void> stop;
    HANDLE readyEvent;
    HRESULT hr;
    IStream *marshaled;
};

static DWORD WINAPI fileStreamWorker(LPVOID param) {
    auto *ctx = static_cast<FileStreamWorkerArgs *>(param);
    auto stop = ctx->stop;
    HANDLE readyEvent = ctx->readyEvent;
    HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    bool initialized = SUCCEEDED(hr);
    if (initialized) {
        auto object = new (std::nothrow) FileStream(ctx->files, ctx->index, ctx->apartment);
        if (!object) {
            hr = E_OUTOFMEMORY;
        } else {
            hr = CoMarshalInterThreadInterfaceInStream(IID_IStream, object, &ctx->marshaled);
            object->Release();
        }
    }
    ctx->apartment.reset();
    ctx->files.reset();
    ctx->stop.reset();
    ctx->hr = hr;
    // SetEvent 之後呼叫端會立即釋放 ctx，不可再存取 ctx。
    SetEvent(readyEvent);
    if (stop) {
        WaitForSingleObject(stop.get(), INFINITE);
    }
    if (initialized) {
        CoUninitialize();
    }
    return 0;
}

static HRESULT makeFileStream(std::shared_ptr<VirtualFiles> files, int index, IStream **result) {
    *result = nullptr;
    auto apartment = std::make_shared<StreamApartment>();
    if (!apartment->stop) {
        return E_OUTOFMEMORY;
    }
    HANDLE readyEvent = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    if (!readyEvent) {
        return HRESULT_FROM_WIN32(GetLastError());
    }
    auto *ctx = new (std::nothrow) FileStreamWorkerArgs{
        std::move(files), index, apartment, apartment->stop, readyEvent, E_FAIL, nullptr
    };
    if (!ctx) {
        CloseHandle(readyEvent);
        return E_OUTOFMEMORY;
    }
    apartment.reset();
    HANDLE threadHandle = CreateThread(nullptr, 0, fileStreamWorker, ctx, 0, nullptr);
    if (!threadHandle) {
        DWORD err = GetLastError();
        delete ctx;
        CloseHandle(readyEvent);
        return HRESULT_FROM_WIN32(err);
    }
    WaitForSingleObject(readyEvent, INFINITE);
    CloseHandle(threadHandle);
    CloseHandle(readyEvent);
    HRESULT hr = ctx->hr;
    IStream *marshaled = ctx->marshaled;
    delete ctx;
    if (FAILED(hr)) {
        return hr;
    }
    return CoGetInterfaceAndReleaseStream(marshaled, IID_IStream, reinterpret_cast<void **>(result));
}

class FileClipboard final : public IDataObject {
    ULONG refs = 1;
    std::shared_ptr<VirtualFiles> files;
    CLIPFORMAT descriptors = static_cast<CLIPFORMAT>(RegisterClipboardFormatW(CFSTR_FILEDESCRIPTORW));
    CLIPFORMAT contents = static_cast<CLIPFORMAT>(RegisterClipboardFormatW(CFSTR_FILECONTENTS));
    CLIPFORMAT effect = static_cast<CLIPFORMAT>(RegisterClipboardFormatW(CFSTR_PREFERREDDROPEFFECT));
public:
    explicit FileClipboard(std::shared_ptr<VirtualFiles> files) : files(std::move(files)) {}
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID iid, void **object) override {
        if (!object) return E_POINTER;
        *object = nullptr;
        if (iid != IID_IUnknown && iid != IID_IDataObject) return E_NOINTERFACE;
        *object = static_cast<IDataObject *>(this);
        AddRef();
        return S_OK;
    }
    ULONG STDMETHODCALLTYPE AddRef() override { return ++refs; }
    ULONG STDMETHODCALLTYPE Release() override {
        const auto count = --refs;
        if (!count) delete this;
        return count;
    }
    HRESULT STDMETHODCALLTYPE QueryGetData(FORMATETC *format) override {
        if (!format) return E_POINTER;
        if (format->dwAspect != DVASPECT_CONTENT) return DV_E_DVASPECT;
        if (format->cfFormat == contents) {
            if (!(format->tymed & TYMED_ISTREAM)) return DV_E_TYMED;
            if (format->lindex == -1) return S_OK;
            if (format->lindex < 0 || static_cast<size_t>(format->lindex) >= files->items.size() ||
                files->items[format->lindex].directory) return DV_E_LINDEX;
            return S_OK;
        }
        if (format->cfFormat != descriptors && format->cfFormat != effect &&
            std::none_of(files->formats.begin(), files->formats.end(), [&](const auto &entry) {
                return entry.first == format->cfFormat;
            })) return DV_E_FORMATETC;
        return format->tymed & TYMED_HGLOBAL ? S_OK : DV_E_TYMED;
    }
    HRESULT STDMETHODCALLTYPE GetData(FORMATETC *format, STGMEDIUM *medium) override {
        if (!medium) return E_POINTER;
        *medium = {};
        auto hr = QueryGetData(format);
        if (FAILED(hr)) return hr;
        if (format->cfFormat == contents) {
            if (format->lindex < 0) return DV_E_LINDEX;
            IStream* stream=nullptr;
            auto created=makeFileStream(files,format->lindex,&stream);
            if(FAILED(created))return created;
            medium->tymed = TYMED_ISTREAM;
            medium->pstm = stream;
            return S_OK;
        }
        const auto raw = std::find_if(files->formats.begin(), files->formats.end(), [&](const auto &entry) {
            return entry.first == format->cfFormat;
        });
        const bool isEffect = format->cfFormat == effect;
        auto size = isEffect ? sizeof(DWORD) : offsetof(FILEGROUPDESCRIPTORW, fgd) + files->items.size() * sizeof(FILEDESCRIPTORW);
        if (raw != files->formats.end()) size = raw->second.size();
        auto memory = GlobalAlloc(GMEM_MOVEABLE | GMEM_ZEROINIT, size);
        if (!memory) return E_OUTOFMEMORY;
        auto ptr = GlobalLock(memory);
        if (!ptr) {
            GlobalFree(memory);
            return E_OUTOFMEMORY;
        }
        if (raw != files->formats.end()) {
            std::memcpy(ptr, raw->second.data(), size);
        } else if (isEffect) {
            *static_cast<DWORD *>(ptr) = DROPEFFECT_COPY;
        } else {
            auto group = static_cast<FILEGROUPDESCRIPTORW *>(ptr);
            group->cItems = static_cast<UINT>(files->items.size());
            auto entries = reinterpret_cast<FILEDESCRIPTORW *>(static_cast<char *>(ptr) + offsetof(FILEGROUPDESCRIPTORW, fgd));
            for (size_t i = 0; i < files->items.size(); ++i) {
                const auto &item = files->items[i];
                auto &entry = entries[i];
                entry.dwFlags = FD_ATTRIBUTES | FD_UNICODE | FD_PROGRESSUI;
                entry.dwFileAttributes = item.directory ? FILE_ATTRIBUTE_DIRECTORY : FILE_ATTRIBUTE_NORMAL;
                if (!item.directory) {
                    entry.dwFlags |= FD_FILESIZE;
                    entry.nFileSizeHigh = static_cast<DWORD>(item.size >> 32);
                    entry.nFileSizeLow = static_cast<DWORD>(item.size);
                }
                std::copy(item.name.c_str(), item.name.c_str() + item.name.size() + 1, entry.cFileName);
            }
        }
        GlobalUnlock(memory);
        medium->tymed = TYMED_HGLOBAL;
        medium->hGlobal = memory;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE EnumFormatEtc(DWORD direction, IEnumFORMATETC **formats) override {
        if (direction != DATADIR_GET) return E_NOTIMPL;
        std::vector<FORMATETC> list = {
            {descriptors, nullptr, DVASPECT_CONTENT, -1, TYMED_HGLOBAL},
            {contents, nullptr, DVASPECT_CONTENT, -1, TYMED_ISTREAM},
            {effect, nullptr, DVASPECT_CONTENT, -1, TYMED_HGLOBAL}
        };
        for (const auto &raw : files->formats)
            list.push_back({raw.first, nullptr, DVASPECT_CONTENT, -1, TYMED_HGLOBAL});
        return SHCreateStdEnumFmtEtc(static_cast<UINT>(list.size()), list.data(), formats);
    }
    HRESULT STDMETHODCALLTYPE GetDataHere(FORMATETC *, STGMEDIUM *) override { return E_NOTIMPL; }
    HRESULT STDMETHODCALLTYPE GetCanonicalFormatEtc(FORMATETC *, FORMATETC *out) override {
        if (out) out->ptd = nullptr;
        return DATA_S_SAMEFORMATETC;
    }
    HRESULT STDMETHODCALLTYPE SetData(FORMATETC *, STGMEDIUM *, BOOL) override { return E_NOTIMPL; }
    HRESULT STDMETHODCALLTYPE DAdvise(FORMATETC *, DWORD, IAdviseSink *, DWORD *) override { return OLE_E_ADVISENOTSUPPORTED; }
    HRESULT STDMETHODCALLTYPE DUnadvise(DWORD) override { return OLE_E_ADVISENOTSUPPORTED; }
    HRESULT STDMETHODCALLTYPE EnumDAdvise(IEnumSTATDATA **) override { return OLE_E_ADVISENOTSUPPORTED; }
};

extern "C" void *ND_NewClipboardFiles(uintptr_t token) {
    auto *files = new (std::nothrow) VirtualFiles();
    if (!files) {
        ND_ReleaseClipboardFiles(token);
        return nullptr;
    }
    files->token = token;
    return files;
}

extern "C" int ND_AddClipboardFile(void *offer, const wchar_t *name, long long size, int directory) {
    auto files = static_cast<VirtualFiles *>(offer);
    if (!name || !*name || wcslen(name) >= MAX_PATH || size < 0) return 0;
    files->items.push_back({name, size, directory != 0});
    return 1;
}

extern "C" int ND_AddClipboardFormat(void *offer, const wchar_t *name, const char *data, int size) {
    auto files = static_cast<VirtualFiles *>(offer);
    CLIPFORMAT id = 0;
    if (wcscmp(name, L"UnicodeText") == 0) id = CF_UNICODETEXT;
    else if (wcscmp(name, L"DIB") == 0) id = CF_DIB;
    else id = static_cast<CLIPFORMAT>(RegisterClipboardFormatW(name));
    if (!id || size <= 0) return 0;
    files->formats.emplace_back(id, std::vector<char>(data, data + size));
    return 1;
}

extern "C" void ND_DeleteClipboardFiles(void *offer) {
    delete static_cast<VirtualFiles *>(offer);
}

extern "C" long ND_PublishClipboardFiles(void *offer, unsigned long expected, unsigned long *sequence) {
    std::unique_ptr<VirtualFiles> owner(static_cast<VirtualFiles *>(offer));
    if (GetClipboardSequenceNumber() != expected) return HRESULT_FROM_WIN32(ERROR_RETRY);
    auto *object = new (std::nothrow) FileClipboard(std::shared_ptr<VirtualFiles>(std::move(owner)));
    if (!object) return E_OUTOFMEMORY;
    if (GetClipboardSequenceNumber() != expected) {
        object->Release();
        return HRESULT_FROM_WIN32(ERROR_RETRY);
    }
    auto result = OleSetClipboard(object);
    if (SUCCEEDED(result)) {
        auto committed = GetClipboardSequenceNumber();
        if (OleIsCurrentClipboard(object) != S_OK) result = HRESULT_FROM_WIN32(ERROR_RETRY);
        else *sequence = committed;
    }
    object->Release();
    return result;
}

// Uses the real filesystem Shell drop target, without changing the clipboard.
extern "C" long ND_TestIsolateClipboard() {
    // Used only by a dedicated child test process. The user's clipboard lives
    // on WinSta0; this process uses its own window station and desktop.
    auto station=CreateWindowStationW(nullptr,0,WINSTA_ALL_ACCESS,nullptr);
    if(!station || !SetProcessWindowStation(station))return HRESULT_FROM_WIN32(GetLastError());
    auto desktop=CreateDesktopW(L"NanoDeskClipboardTest",nullptr,nullptr,0,GENERIC_ALL,nullptr);
    if(!desktop || !SetThreadDesktop(desktop))return HRESULT_FROM_WIN32(GetLastError());
    return S_OK;
}
extern "C" long ND_TestClipboardOLEInit() { return OleInitialize(nullptr); }
extern "C" void ND_TestClipboardOLEClose() { OleSetClipboard(nullptr);OleUninitialize(); }

extern "C" long ND_TestFolderSource(const wchar_t* path) {
    auto owner=CreateWindowExW(0,L"STATIC",L"",0,0,0,0,0,HWND_MESSAGE,nullptr,nullptr,nullptr);
    if(!owner)return HRESULT_FROM_WIN32(GetLastError());
    if(!OpenClipboard(owner)){auto hr=HRESULT_FROM_WIN32(GetLastError());DestroyWindow(owner);return hr;}
    EmptyClipboard();
    auto size=sizeof(DROPFILES)+(wcslen(path)+2)*sizeof(wchar_t);
    auto memory=GlobalAlloc(GMEM_MOVEABLE|GMEM_ZEROINIT,size);
    auto drop=static_cast<DROPFILES*>(GlobalLock(memory));
    drop->pFiles=sizeof(DROPFILES);drop->fWide=TRUE;
    wcscpy(reinterpret_cast<wchar_t*>(reinterpret_cast<char*>(drop)+sizeof(DROPFILES)),path);
    GlobalUnlock(memory);SetClipboardData(CF_HDROP,memory);
    const unsigned char text[]={'x',0,0,0,0xaa,0xbb};
    auto string=GlobalAlloc(GMEM_MOVEABLE,sizeof(text));auto buffer=GlobalLock(string);
    memcpy(buffer,text,sizeof(text));GlobalUnlock(string);SetClipboardData(CF_UNICODETEXT,string);
    auto preview=GlobalAlloc(GMEM_MOVEABLE|GMEM_ZEROINIT,3);SetClipboardData(CF_DIB,preview);
    CloseClipboard();DestroyWindow(owner);return S_OK;
}

extern "C" long ND_TestPasteCurrentClipboard(const wchar_t* destination) {
    IDataObject* object=nullptr;auto hr=OleGetClipboard(&object);if(FAILED(hr))return hr;
    PIDLIST_ABSOLUTE pidl=nullptr;hr=SHParseDisplayName(destination,nullptr,&pidl,0,nullptr);
    if(FAILED(hr)){object->Release();return hr;}
    IShellFolder* folder=nullptr;hr=SHBindToObject(nullptr,pidl,nullptr,IID_PPV_ARGS(&folder));CoTaskMemFree(pidl);
    if(FAILED(hr)){object->Release();return hr;}
    IDropTarget* target=nullptr;hr=folder->CreateViewObject(nullptr,IID_PPV_ARGS(&target));folder->Release();
    if(SUCCEEDED(hr)) {
        DWORD effect=DROPEFFECT_COPY;POINTL point={};hr=target->DragEnter(object,MK_LBUTTON,point,&effect);
        if(SUCCEEDED(hr)&&effect){effect=DROPEFFECT_COPY;hr=target->Drop(object,0,point,&effect);}
        else {target->DragLeave();if(SUCCEEDED(hr))hr=DV_E_FORMATETC;}
        target->Release();
    }
    object->Release();return hr;
}

extern "C" long ND_TestClipboardFolderPaste(uintptr_t token,const wchar_t* destination) {
    auto initialized=OleInitialize(nullptr);
    struct Cleanup { HRESULT h;~Cleanup(){if(SUCCEEDED(h))OleUninitialize();} } cleanup{initialized};
    auto files=std::make_shared<VirtualFiles>();files->token=token;
    if(FAILED(initialized)) return initialized;
    files->items={{L"folder",0,true},{L"folder\\empty",0,true},{L"folder\\nested",0,true},{L"folder\\nested\\file.txt",5,false}};
    PIDLIST_ABSOLUTE pidl=nullptr;
    auto hr=SHParseDisplayName(destination,nullptr,&pidl,0,nullptr);
    if(FAILED(hr)) return hr;
    IShellFolder* folder=nullptr;
    hr=SHBindToObject(nullptr,pidl,nullptr,IID_PPV_ARGS(&folder));
    CoTaskMemFree(pidl);
    if(FAILED(hr)) return hr;
    IDropTarget* target=nullptr;
    hr=folder->CreateViewObject(nullptr,IID_PPV_ARGS(&target));folder->Release();
    if(FAILED(hr)) return hr;
    auto object=new FileClipboard(files);
    IDataObject* clipboardObject=nullptr;
    if(GetEnvironmentVariableW(L"NANODESK_ISOLATED_CLIPBOARD_TEST",nullptr,0)) {
        hr=OleSetClipboard(object);
        if(SUCCEEDED(hr))hr=OleGetClipboard(&clipboardObject);
        if(FAILED(hr)){object->Release();target->Release();return hr;}
    } else {clipboardObject=object;clipboardObject->AddRef();}
    DWORD effect=DROPEFFECT_COPY;POINTL point={};
    hr=target->DragEnter(clipboardObject,MK_LBUTTON,point,&effect);
    if(SUCCEEDED(hr) && effect) { effect=DROPEFFECT_COPY;hr=target->Drop(clipboardObject,0,point,&effect); }
    else {target->DragLeave();if(SUCCEEDED(hr))hr=DV_E_FORMATETC;}
    clipboardObject->Release();
    if(GetEnvironmentVariableW(L"NANODESK_ISOLATED_CLIPBOARD_TEST",nullptr,0)) OleSetClipboard(nullptr);
    object->Release();target->Release();
    return hr;
}

extern "C" int ND_TestClipboardObject(uintptr_t token) {
 auto init=CoInitializeEx(nullptr,COINIT_APARTMENTTHREADED);
 struct Uninitialize{HRESULT h;~Uninitialize(){if(SUCCEEDED(h))CoUninitialize();}} uninit{init};
    auto files = std::make_shared<VirtualFiles>();
    files->token = token;
    files->items.push_back({L"folder", 0, true});
    files->items.push_back({L"folder\\file.txt", 5, false});
    FileClipboard object(files);
    IEnumFORMATETC *formats = nullptr;
    if (FAILED(object.EnumFormatEtc(DATADIR_GET, &formats))) return 1;
    FORMATETC descriptor{}, content{};
    ULONG fetched = 0;
    auto hr = formats->Next(1, &descriptor, &fetched);
    if (hr == S_OK) hr = formats->Next(1, &content, &fetched);
    formats->Release();
    if (hr != S_OK || object.QueryGetData(&content) != S_OK) return 2;
    STGMEDIUM data{};
    if (FAILED(object.GetData(&descriptor, &data))) return 3;
    auto group = static_cast<FILEGROUPDESCRIPTORW *>(GlobalLock(data.hGlobal));
    bool valid = group && group->cItems == 2 &&
        group->fgd[0].dwFileAttributes == FILE_ATTRIBUTE_DIRECTORY &&
        group->fgd[1].nFileSizeLow == 5;
    if (group) GlobalUnlock(data.hGlobal);
    ReleaseStgMedium(&data);
    if (!valid) return 4;
    content.lindex = 1;
    if (FAILED(object.GetData(&content, &data))) return 5;
    STATSTG stat{};
    hr = data.pstm->Stat(&stat, STATFLAG_NONAME);
    if (FAILED(hr) || stat.cbSize.QuadPart != 5) {
        ReleaseStgMedium(&data);
        return 6;
    }
    char buffer[8]{};
    ULONG read = 0;
    hr = data.pstm->Read(buffer, sizeof(buffer), &read);
    ReleaseStgMedium(&data);
    return hr == S_FALSE && read == 5 && std::memcmp(buffer, "hello", 5) == 0 ? 0 : 7;
}

struct TestClipboardReaderArgs {
    IStream *marshaled;
    HANDLE done;
    std::shared_ptr<std::atomic<int>> result;
};

static DWORD WINAPI testClipboardReaderThread(LPVOID param) {
    auto *ctx = static_cast<TestClipboardReaderArgs *>(param);
    IStream *marshaled = ctx->marshaled;
    HANDLE done = ctx->done;
    auto result = ctx->result;
    delete ctx;
    auto init = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    IStream *remote = nullptr;
    if (SUCCEEDED(init)) {
        if (SUCCEEDED(CoGetInterfaceAndReleaseStream(marshaled, IID_IStream, reinterpret_cast<void **>(&remote)))) {
            char data[5]{};
            ULONG read = 0;
            auto hr = remote->Read(data, 5, &read);
            remote->Release();
            if (SUCCEEDED(hr) && read == 5 && std::memcmp(data, "hello", 5) == 0) *result = 0;
        }
    } else {
        marshaled->Release();
    }
    if (SUCCEEDED(init)) CoUninitialize();
    SetEvent(done);
    return 0;
}

extern "C" int ND_TestClipboardStreamWhileSTAWaits(uintptr_t token) {
    auto init = CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
    struct Uninitialize { HRESULT h; ~Uninitialize() { if (SUCCEEDED(h)) CoUninitialize(); } } uninit{init};
    auto files = std::make_shared<VirtualFiles>();
    files->token = token;
    files->items.push_back({L"file.txt", 5, false});
    IStream *stream = nullptr;
    if (FAILED(makeFileStream(files, 0, &stream))) return 1;
    IStream *marshaled = nullptr;
    auto hr = CoMarshalInterThreadInterfaceInStream(IID_IStream, stream, &marshaled);
    stream->Release();
    if (FAILED(hr)) return 2;
    HANDLE done = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    if (!done) { marshaled->Release(); return 3; }
    auto result = std::make_shared<std::atomic<int>>(4);
    auto *args = new (std::nothrow) TestClipboardReaderArgs{marshaled, done, result};
    if (!args) { CloseHandle(done); marshaled->Release(); return 3; }
    HANDLE reader = CreateThread(nullptr, 0, testClipboardReaderThread, args, 0, nullptr);
    if (!reader) { delete args; CloseHandle(done); marshaled->Release(); return 3; }
    // 刻意不派送 STA 訊息，驗證另一 apartment 讀取不會死結。
    if (WaitForSingleObject(done, 3000) != WAIT_OBJECT_0) {
        CloseHandle(reader);
        return 5;
    }
    WaitForSingleObject(reader, INFINITE);
    CloseHandle(reader);
    CloseHandle(done);
    return result->load();
}
