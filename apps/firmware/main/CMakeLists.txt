# The lock application lives in ../src so the existing source layout is kept.
file(GLOB_RECURSE SMARTLOCK_SRCS "${CMAKE_CURRENT_LIST_DIR}/../src/*.cpp")

idf_component_register(SRCS ${SMARTLOCK_SRCS}
                       INCLUDE_DIRS "../src"
                       REQUIRES face_auth MFRC522 nvs_flash esp_wifi esp_netif
                                espressif__network_provisioning  # WiFi.h includes its headers
                                mqtt esp_http_client json)  # MQTT and camera upload over Wi-Fi
