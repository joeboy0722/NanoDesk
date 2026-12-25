cmake_minimum_required(VERSION 3.22.1)
project(nanodesk_jni LANGUAGES C)

add_library(nanodesk_core SHARED IMPORTED)
set_target_properties(nanodesk_core PROPERTIES
    IMPORTED_LOCATION "${CMAKE_CURRENT_SOURCE_DIR}/../jniLibs/${ANDROID_ABI}/libnanodesk_core.so"
)

add_library(nanodesk_jni SHARED nanodesk_jni.c)

target_include_directories(nanodesk_jni PRIVATE
    "${CMAKE_CURRENT_SOURCE_DIR}/../jniLibs/${ANDROID_ABI}"
)

target_link_libraries(nanodesk_jni
    nanodesk_core
    log
)
