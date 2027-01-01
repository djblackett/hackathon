// One request per process. Build with the Windows SDK and the static CRT.
#include <windows.h>
#include <winrt/Windows.Data.Pdf.h>
#include <winrt/Windows.Storage.Streams.h>
#include <winrt/Windows.Foundation.h>
#include <shcore.h>
#include <shlwapi.h>
#include <d2d1_1.h>
#include <d3d11.h>
#include <wincodec.h>
#include <windows.data.pdf.interop.h>
#include <cmath>
#include <cstdio>
#include <vector>

using namespace winrt;
using namespace Windows::Data::Pdf;
using namespace Windows::Storage::Streams;

// Draws in software. RenderToStreamAsync would take the graphics card, and with
// it the driver of its maker and whatever that loads, into the process that
// reads the file.
static std::vector<BYTE> draw(PdfPage const& page, UINT32 width, UINT32 height) {
    com_ptr<ID3D11Device> device;
    check_hresult(D3D11CreateDevice(nullptr, D3D_DRIVER_TYPE_WARP, nullptr, D3D11_CREATE_DEVICE_BGRA_SUPPORT,
        nullptr, 0, D3D11_SDK_VERSION, device.put(), nullptr, nullptr));
    auto dxgi = device.as<IDXGIDevice>();
    com_ptr<IPdfRendererNative> renderer;
    check_hresult(PdfCreateRenderer(dxgi.get(), renderer.put()));
    com_ptr<ID2D1Device> d2d;
    check_hresult(D2D1CreateDevice(dxgi.get(), nullptr, d2d.put()));
    com_ptr<ID2D1DeviceContext> context;
    check_hresult(d2d->CreateDeviceContext(D2D1_DEVICE_CONTEXT_OPTIONS_NONE, context.put()));
    auto format = D2D1::PixelFormat(DXGI_FORMAT_B8G8R8A8_UNORM, D2D1_ALPHA_MODE_PREMULTIPLIED);
    com_ptr<ID2D1Bitmap1> target, readable;
    check_hresult(context->CreateBitmap(D2D1::SizeU(width, height), nullptr, 0,
        D2D1::BitmapProperties1(D2D1_BITMAP_OPTIONS_TARGET, format), target.put()));
    check_hresult(context->CreateBitmap(D2D1::SizeU(width, height), nullptr, 0,
        D2D1::BitmapProperties1(D2D1_BITMAP_OPTIONS_CPU_READ | D2D1_BITMAP_OPTIONS_CANNOT_DRAW, format), readable.put()));
    context->SetTarget(target.get());
    auto white = D2D1::ColorF(D2D1::ColorF::White);
    auto how = PdfRenderParams(D2D1::RectF(), width, height, white, TRUE);
    context->BeginDraw();
    context->Clear(white);
    check_hresult(renderer->RenderPageToDeviceContext(winrt::get_unknown(page), context.get(), &how));
    check_hresult(context->EndDraw());
    check_hresult(readable->CopyFromBitmap(nullptr, target.get(), nullptr));
    D2D1_MAPPED_RECT pixels;
    check_hresult(readable->Map(D2D1_MAP_OPTIONS_READ, &pixels));

    auto wic = create_instance<IWICImagingFactory>(CLSID_WICImagingFactory);
    com_ptr<IStream> out;
    check_hresult(CreateStreamOnHGlobal(nullptr, TRUE, out.put()));
    com_ptr<IWICBitmapEncoder> encoder;
    check_hresult(wic->CreateEncoder(GUID_ContainerFormatPng, nullptr, encoder.put()));
    check_hresult(encoder->Initialize(out.get(), WICBitmapEncoderNoCache));
    com_ptr<IWICBitmapFrameEncode> frame;
    check_hresult(encoder->CreateNewFrame(frame.put(), nullptr));
    check_hresult(frame->Initialize(nullptr));
    check_hresult(frame->SetSize(width, height));
    WICPixelFormatGUID kind = GUID_WICPixelFormat32bppBGRA; // all of it is opaque
    check_hresult(frame->SetPixelFormat(&kind));
    if (kind != GUID_WICPixelFormat32bppBGRA) throw_hresult(E_FAIL);
    check_hresult(frame->WritePixels(height, pixels.pitch, pixels.pitch * height, pixels.bits));
    check_hresult(frame->Commit());
    check_hresult(encoder->Commit());
    STATSTG about{};
    check_hresult(out->Stat(&about, STATFLAG_NONAME));
    std::vector<BYTE> bytes(static_cast<size_t>(about.cbSize.QuadPart));
    check_hresult(out->Seek({}, STREAM_SEEK_SET, nullptr));
    ULONG got = 0;
    check_hresult(out->Read(bytes.data(), static_cast<ULONG>(bytes.size()), &got));
    bytes.resize(got);
    return bytes;
}

int wmain(int argc, wchar_t** argv) try {
    if (argc != 4 && argc != 5) return 1;
    auto number = _wtoi(argv[argc - 2]);
    auto side = _wtoi(argv[argc - 1]);
    if (number < 1 || number > 100000 || side < 16 || side > 2048) return 1;

    init_apartment(apartment_type::multi_threaded);
    IRandomAccessStream input{nullptr};
    if (argc == 5) {
        // A read-only section with the verified bytes. No file is opened.
        auto section = reinterpret_cast<HANDLE>(_wcstoui64(argv[1], nullptr, 10));
        auto size = wcstoul(argv[2], nullptr, 10);
        if (!size || size > 64u << 20) return 1;
        auto view = static_cast<const BYTE*>(MapViewOfFile(section, FILE_MAP_READ, 0, 0, size));
        if (!view) return 9;
        com_ptr<IStream> memory;
        memory.attach(SHCreateMemStream(view, size));
        if (!memory) return 9;
        check_hresult(CreateRandomAccessStreamOverStream(memory.get(), BSOS_DEFAULT,
            guid_of<IRandomAccessStream>(), put_abi(input)));
    } else {
        check_hresult(CreateRandomAccessStreamOnFile(argv[1], STGM_READ,
            guid_of<IRandomAccessStream>(), put_abi(input)));
    }
    auto pdf = PdfDocument::LoadFromStreamAsync(input).get();
    auto count = pdf.PageCount();
    if (number > count) return 2;
    auto page = pdf.GetPage(number - 1);
    auto size = page.Size();
    // Reject non-finite, degenerate and oversized pages before rasterization.
    auto valid = [](float n) { return n >= 1 && n <= 19200; };
    if (!valid(size.Width) || !valid(size.Height) ||
        (std::max)(size.Width, size.Height) > 64 * (std::min)(size.Width, size.Height)) return 3;
    auto scale = side / (std::max)(size.Width, size.Height);
    auto width = static_cast<UINT32>((std::max)(1L, std::lround(size.Width * scale)));
    auto height = static_cast<UINT32>((std::max)(1L, std::lround(size.Height * scale)));
    auto bytes = draw(page, width, height);
    if (bytes.empty() || bytes.size() > 20u << 20) return 4;
    auto length = static_cast<DWORD>(bytes.size());
    DWORD written;
    HANDLE pipe = GetStdHandle(STD_OUTPUT_HANDLE);
    if (!WriteFile(pipe, &count, sizeof(count), &written, nullptr) || written != sizeof(count)) return 6;
    return WriteFile(pipe, bytes.data(), length, &written, nullptr) && written == length ? 0 : 7;
} catch (...) {
    return 8; // Includes locked files. Never request a password.
}
