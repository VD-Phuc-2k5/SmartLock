#pragma once

#include "../config/ConfigManager.h"
#include <WebServer.h>

class WebConfigService
{
  private:
    ConfigManager &configManager;
    WebServer server;

    void handleRoot();
    void handleSave();
    void handleReset();
    void startServer();

    bool serverStarted = false;

  public:
    explicit WebConfigService(ConfigManager &manager);

    // Opens the setup AP only when there is no saved config.
    bool begin();

    // Setup AP SmartLock-Setup (http://192.168.4.1), also used when the
    // saved Wi-Fi cannot be reached.
    bool startAccessPoint();

    // Serves the same page on the home Wi-Fi (http://<board IP>/).
    void startOnNetwork();

    void handleClient();
};