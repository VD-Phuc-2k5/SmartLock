#pragma once
#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <string>
#include <cctype>
class String {
    std::string text;
public:
    String(const char *s = "") : text(s ? s : "") {}
    size_t length() const { return text.size(); }
    const char *c_str() const { return text.c_str(); }
    bool operator==(const char *s) const { return text == s; }
    bool operator==(const String &s) const { return text == s.text; }
};
struct FakeSerial { void println(const char *) {} };
inline FakeSerial Serial;
inline uint64_t fakeUptime = 0;
inline uint32_t millis() { return fakeUptime; }
inline void configTime(long, int, const char *, const char *) {}
#define strlcpy testStrlcpy
inline size_t testStrlcpy(char *dest, const char *src, size_t size) {
    if (size) { std::strncpy(dest, src, size-1); dest[size-1] = 0; }
    return std::strlen(src);
}
