// 只在测试中将确定的合成 PCM WAV 编码为 APE。
#include "All.h"
#include "MACLib.h"
#include <cstdlib>
int main(int argc, char **argv) {
    if (argc != 4) return 2;
    return CompressFile(argv[1], argv[2], std::atoi(argv[3]), nullptr, 1, nullptr);
}
