# SmartLock firmware: ESP-IDF 5.5.2 with Arduino-ESP32 as a component.
cmake_minimum_required(VERSION 3.16)

set(EXTRA_COMPONENT_DIRS
    "${CMAKE_CURRENT_LIST_DIR}/components"
    "${CMAKE_CURRENT_LIST_DIR}/edge-ai/face-edge/components")

include($ENV{IDF_PATH}/tools/cmake/project.cmake)
# Only build components reachable from main (Arduino pulls many optional ones).
idf_build_set_property(MINIMAL_BUILD ON)
project(smartlock)
