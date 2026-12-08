#include "log/AccessLogger.h"
#include "rfid/CardCache.h"
#include <cJSON.h>
#include <cassert>
#include <iostream>
#include <vector>

struct FakeMqtt : IMqttClient {
    bool connected = false;
    bool accept = true;
    std::vector<std::pair<std::string,std::string>> messages;
    void begin() override {}
    void loop() override {}
    bool subscribe(const char *, MqttMessageHandler) override { return true; }
    bool publish(const char *topic,const char *payload) override {
        if(!connected || !accept) return false;
        messages.emplace_back(topic,payload); return true;
    }
    bool isConnected() const override { return connected; }
};
std::string eventId(const std::string &json) {
    cJSON *doc=cJSON_Parse(json.c_str());
    std::string id=cJSON_GetObjectItemCaseSensitive(doc,"eventId")->valuestring;
    cJSON_Delete(doc); return id;
}
int main() {
    CardCache cards;
    assert(!cards.contains("AA"));
    assert(cards.replace(R"({"cards":[{"uid":"AA","userId":"11111111-1111-1111-1111-111111111111"}]})"));
    assert(cards.contains("AA"));
    assert(!cards.contains("A"));
    assert(!cards.replace(R"({"cards":[{"uid":"AA","userId":""}]})"));
    assert(cards.contains("AA")); // Broken/truncated payload cannot partially replace grants.
    CardCache rebootedCards;
    assert(rebootedCards.contains("AA"));
    assert(cards.replace(R"({"cards":[]})"));
    assert(!rebootedCards.contains("AA"));

    FakeMqtt mqtt;
    AccessLogger first(mqtt);
    first.begin();
    fakeUptime=100;
    assert(first.record("AA","offline",true,"card+face"));
    assert(mqtt.messages.empty());
    // Reconstructing the object simulates reset: no process memory is retained.
    AccessLogger afterReset(mqtt);
    fakeUptime=0;
    afterReset.begin();
    mqtt.connected=true;
    afterReset.flush();
    assert(mqtt.messages.size()==1);
    const std::string original=mqtt.messages.back().second;
    const std::string id=eventId(original);
    afterReset.acknowledge("wrong-id");
    afterReset.flush();
    assert(mqtt.messages.size()==1);
    fakeUptime+=5000;
    afterReset.flush();
    assert(mqtt.messages.size()==2 && eventId(mqtt.messages.back().second)==id);
    afterReset.acknowledge(id.c_str());
    AccessLogger afterAck(mqtt);
    afterAck.begin();
    afterAck.flush();
    assert(mqtt.messages.size()==2); // ACK, and only ACK, durably removes the item.
    assert(afterAck.enqueue(R"({"phase":"enroll","state":"done","uid":"AA","sample":3,"total":3})",true));
    afterAck.flush();
    assert(mqtt.messages.back().first.find("face/status")!=std::string::npos);
    afterAck.acknowledge(eventId(mqtt.messages.back().second).c_str());
    Preferences::failWrites=true;
    assert(!afterAck.record("AA","offline",true,"card+face"));
    Preferences::failWrites=false;
    mqtt.connected=false;
    for(int i=0;i<128;++i) assert(afterAck.record("AA","offline",false,"No network"));
    assert(!afterAck.record("AA","offline",true,"card+face"));
    mqtt.connected=true;
    afterAck.flush();
    const std::string oldestId=eventId(mqtt.messages.back().second);
    AccessLogger fullReboot(mqtt);
    fullReboot.begin();
    fullReboot.flush();
    assert(eventId(mqtt.messages.back().second)==oldestId); // Full queue keeps oldest audit data.
    std::cout << "offline storage tests passed\n";
}
