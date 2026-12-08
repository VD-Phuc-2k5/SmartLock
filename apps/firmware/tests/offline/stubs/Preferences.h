#pragma once
#include "Arduino.h"
#include <map>
#include <vector>
class Preferences {
    std::string prefix;
public:
    inline static std::map<std::string,std::vector<uint8_t>> disk;
    inline static bool failWrites = false;
    bool begin(const char *name, bool = false, const char *partition = "nvs") { prefix = std::string(partition)+"/"+name+"/"; return true; }
    void end() {}
    size_t getBytesLength(const char *key) { auto it = disk.find(prefix+key); return it==disk.end() ? 0 : it->second.size(); }
    size_t getBytes(const char *key, void *out, size_t size) {
        auto it = disk.find(prefix+key); if(it==disk.end() || it->second.size()>size) return 0;
        std::memcpy(out,it->second.data(),it->second.size()); return it->second.size();
    }
    size_t putBytes(const char *key, const void *value, size_t size) {
        if(failWrites) return 0;
        const uint8_t *bytes=static_cast<const uint8_t*>(value); disk[prefix+key]={bytes,bytes+size}; return size;
    }
    uint64_t getULong64(const char *key,uint64_t fallback) { uint64_t value; return getBytes(key,&value,sizeof(value)) ? value : fallback; }
    size_t putULong64(const char *key,uint64_t value) { return putBytes(key,&value,sizeof(value)); }
    String getString(const char *key,const char *fallback) {
        auto it=disk.find(prefix+key); return it==disk.end() ? String(fallback) : String(reinterpret_cast<const char*>(it->second.data()));
    }
    size_t putString(const char *key,const char *value) { return putBytes(key,value,strlen(value)+1); }
    bool remove(const char *key) { return !failWrites && disk.erase(prefix+key)>0; }
};
