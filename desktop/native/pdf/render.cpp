// One request per process. Build with the Windows SDK and the static CRT.
#include <windows.h>
#include <winrt/Windows.Data.Pdf.h>
#include <winrt/Windows.Storage.Streams.h>
#include <winrt/Windows.Foundation.h>
#include <shcore.h>
#include <cmath>
#include <cstdio>

using namespace winrt;
using namespace Windows::Data::Pdf;
using namespace Windows::Storage::Streams;

int wmain(int argc, wchar_t** argv) try {
    if (argc != 4) return 1;
    auto number = _wtoi(argv[2]);
    auto side = _wtoi(argv[3]);
    if (number < 1 || number > 100000 || side < 16 || side > 2048) return 1;

    init_apartment(apartment_type::multi_threaded);
    IRandomAccessStream input{nullptr};
    check_hresult(CreateRandomAccessStreamOnFile(argv[1], STGM_READ,
        guid_of<IRandomAccessStream>(), put_abi(input)));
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
    PdfPageRenderOptions options;
    options.DestinationWidth((std::max)(1L, std::lround(size.Width * scale)));
    options.DestinationHeight((std::max)(1L, std::lround(size.Height * scale)));
    InMemoryRandomAccessStream output;
    page.RenderToStreamAsync(output, options).get();
    if (!output.Size() || output.Size() > 20 << 20) return 4;
    DataReader reader(output.GetInputStreamAt(0));
    auto length = static_cast<uint32_t>(output.Size());
    if (reader.LoadAsync(length).get() != length) return 5;
    std::vector<uint8_t> bytes(length);
    reader.ReadBytes(bytes);
    DWORD written;
    HANDLE pipe = GetStdHandle(STD_OUTPUT_HANDLE);
    if (!WriteFile(pipe, &count, sizeof(count), &written, nullptr) || written != sizeof(count)) return 6;
    return WriteFile(pipe, bytes.data(), length, &written, nullptr) && written == length ? 0 : 7;
} catch (...) {
    return 8; // Includes locked files. Never request a password.
}
