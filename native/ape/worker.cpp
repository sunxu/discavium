// SDK 13.61 进程隔离边界。进程不接收文件名，不直接打开音源。
#include "All.h"
#include "IAPEIO.h"
#include "MACLib.h"
#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <memory>
#include <vector>
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif

namespace {
constexpr uint32_t maxRead = 1024 * 1024;
constexpr uint64_t maxFrameBytes = 64ULL * 1024 * 1024;
constexpr uint64_t badRead = 0xffffffff;
constexpr unsigned char sourceRead = 1, formatInfo = 2, frameData = 3, failure = 4;

bool readBytes(void *p, size_t n) { return fread(p, 1, n, stdin) == n; }
bool writeBytes(const void *p, size_t n) { return fwrite(p, 1, n, stdout) == n; }
bool readNumber(uint64_t &v, unsigned n) {
    unsigned char b[8];
    if (!readBytes(b, n)) return false;
    v = 0;
    for (unsigned i = 0; i < n; ++i) v |= uint64_t(b[i]) << (8 * i);
    return true;
}
bool writeNumber(uint64_t v, unsigned n) {
    unsigned char b[8];
    for (unsigned i = 0; i < n; ++i) b[i] = static_cast<unsigned char>(v >> (8 * i));
    return writeBytes(b, n);
}
bool flush() { return fflush(stdout) == 0; }
int fail(int code) {
    writeBytes(&failure, 1); writeNumber(static_cast<uint32_t>(code), 4); flush();
    return 1;
}

// 仅逻辑偏移。真正的 ReaderAt 仍由 Go 管理已授权且固定的只读文件句柄。
// SDK 边界的读取可拆为有限消息，不将任意 SDK 长度用作 IPC 分配大小。
class Source final : public APE::IAPEIO {
public:
    explicit Source(APE::int64 size) : size_(size) {}
    int Open(const APE::str_utfn *, bool) override { return APE_ERROR_IO_READ; }
    int Close() override { return APE_ERROR_SUCCESS; }
    int Write(const void *, APE::int64, APE::int64 *) override { return APE_ERROR_IO_WRITE; }
    int Create(const APE::str_utfn *) override { return APE_ERROR_IO_WRITE; }
    int Delete() override { return APE_ERROR_IO_WRITE; }
    int SetEOF() override { return APE_ERROR_IO_WRITE; }
    unsigned char *GetBuffer(int *n) override { if (n) *n = 0; return nullptr; }
    APE::int64 GetPosition() override { return position_; }
    APE::int64 GetSize() override { return size_; }
    int Seek(APE::int64 offset, APE::SeekMethod method) override {
        APE::int64 base;
        if (method == APE::SeekFileBegin) base = 0;
        else if (method == APE::SeekFileCurrent) base = position_;
        else if (method == APE::SeekFileEnd) base = size_;
        else return APE_ERROR_IO_READ;
        if (offset < -base || offset > size_ - base) return APE_ERROR_IO_READ;
        position_ = base + offset;
        return APE_ERROR_SUCCESS;
    }
    int Read(void *p, APE::int64 n, APE::int64 *got) override {
        if (got) *got = 0;
        if (n < 0 || (!p && n)) return APE_ERROR_IO_READ;
        auto *out = static_cast<unsigned char *>(p);
        const APE::int64 wanted = std::min(n, size_ - position_);
        APE::int64 done = 0;
        // SDK 的单线程随机解码读路径；每条请求/响应必须完整。
        while (done < wanted) {
            auto count = static_cast<uint32_t>(std::min<APE::int64>(wanted - done, maxRead));
            uint64_t actual = 0;
            if (!writeBytes(&sourceRead, 1) || !writeNumber(position_, 8) || !writeNumber(count, 4) || !flush() ||
                !readNumber(actual, 4) || actual == badRead || actual != count || !readBytes(out + done, count)) {
                if (got) *got = done;
                poisoned_ = true;
                return APE_ERROR_IO_READ;
            }
            position_ += count;
            done += count;
        }
        if (got) *got = done;
        return n && !done ? APE_ERROR_IO_READ : APE_ERROR_SUCCESS;
    }
    bool poisoned() const { return poisoned_; }
private:
    APE::int64 size_, position_ = 0;
    bool poisoned_ = false;
};

int run() {
    uint64_t size = 0;
    if (!readNumber(size, 8) || !size || size > INT64_MAX) return fail(APE_ERROR_INVALID_INPUT_FILE);
    Source source(static_cast<APE::int64>(size));
    int error = 0;
    std::unique_ptr<APE::IAPEDecompress> decoder(CreateIAPEDecompressEx(&source, &error));
    if (!decoder || error || source.poisoned()) return fail(error ? error : APE_ERROR_INVALID_INPUT_FILE);
    decoder->SetNumberOfThreads(1);
    using Info = APE::IAPEDecompress;
    const auto rate = decoder->GetInfo(Info::APE_INFO_SAMPLE_RATE);
    const auto bits = decoder->GetInfo(Info::APE_INFO_BITS_PER_SAMPLE);
    const auto channels = decoder->GetInfo(Info::APE_INFO_CHANNELS);
    const auto align = decoder->GetInfo(Info::APE_INFO_BLOCK_ALIGN);
    const auto total = decoder->GetInfo(Info::APE_INFO_TOTAL_BLOCKS);
    const auto per = decoder->GetInfo(Info::APE_INFO_BLOCKS_PER_FRAME);
    const auto frames = decoder->GetInfo(Info::APE_INFO_TOTAL_FRAMES);
    if (rate <= 0 || rate > UINT32_MAX || channels <= 0 || channels > 32 ||
        (bits != 8 && bits != 16 && bits != 24 && bits != 32) || align != channels * (bits / 8) ||
        total <= 0 || per <= 0 || uint64_t(per) > maxFrameBytes / align ||
        frames != 1 + (total - 1) / per) return fail(APE_ERROR_INVALID_INPUT_FILE);
    if (!writeBytes(&formatInfo, 1) || !writeNumber(rate, 8) || !writeNumber(bits, 8) || !writeNumber(channels, 8) ||
        !writeNumber(total, 8) || !writeNumber(per, 8) || !flush()) return 1;
    uint64_t index;
    while (readNumber(index, 8)) {
        if (index >= uint64_t(frames)) return fail(APE_ERROR_INVALID_FUNCTION_PARAMETER);
        const auto start = static_cast<APE::int64>(index) * per;
        const auto count = std::min(per, total - start);
        if (decoder->GetInfo(Info::APE_INFO_FRAME_BLOCKS, index) != count) return fail(APE_ERROR_INVALID_INPUT_FILE);
        std::vector<unsigned char> pcm(static_cast<size_t>(count * align));
        error = decoder->Seek(start);
        if (error || source.poisoned()) return fail(error ? error : APE_ERROR_IO_READ);
        APE::int64 got = 0;
        APE::IAPEDecompress::APE_GET_DATA_PROCESSING processing{true, false, false};
        error = decoder->GetData(pcm.data(), count, &got, &processing);
        // SDK 可能在 CRC 失败时仍返回全部采样。绝不发送失败帧的任何 PCM。
        if (error || got != count || source.poisoned()) return fail(error ? error : APE_ERROR_IO_READ);
        if (!writeBytes(&frameData, 1) || !writeNumber(pcm.size(), 4) || !writeBytes(pcm.data(), pcm.size()) || !flush()) return 1;
    }
    return feof(stdin) ? 0 : 1;
}
} // namespace

int main() {
#ifdef _WIN32
    if (_setmode(_fileno(stdin), _O_BINARY) < 0 || _setmode(_fileno(stdout), _O_BINARY) < 0) return 1;
#endif
    try { return run(); } catch (...) { return fail(APE_ERROR_UNDEFINED); }
}
