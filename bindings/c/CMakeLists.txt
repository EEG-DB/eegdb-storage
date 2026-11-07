cmake_minimum_required(VERSION 3.16)
project(eegdb_storage_c VERSION 0.1.0 LANGUAGES C)
include(GNUInstallDirs)
include(CMakePackageConfigHelpers)

if(CMAKE_SYSTEM_NAME STREQUAL "Darwin")
  set(EEGDB_STORAGE_NATIVE_EXT "dylib")
  set(EEGDB_STORAGE_WRAPPER_EXT "dylib")
elseif(CMAKE_SYSTEM_NAME STREQUAL "Linux")
  set(EEGDB_STORAGE_NATIVE_EXT "so")
  set(EEGDB_STORAGE_WRAPPER_EXT "so")
else()
  message(FATAL_ERROR "The packaged native EEGDB storage library supports Linux and macOS")
endif()

set(EEGDB_STORAGE_NATIVE_DIR "" CACHE PATH
    "Directory containing the native library and libeegdb-storage.h")
if(NOT EEGDB_STORAGE_NATIVE_DIR)
  message(FATAL_ERROR "Set EEGDB_STORAGE_NATIVE_DIR to the output of build_c_sdk.sh")
endif()

set(EEGDB_STORAGE_NATIVE_LIBRARY
    "${EEGDB_STORAGE_NATIVE_DIR}/libeegdb-storage.${EEGDB_STORAGE_NATIVE_EXT}")
set(EEGDB_STORAGE_NATIVE_HEADER
    "${EEGDB_STORAGE_NATIVE_DIR}/libeegdb-storage.h")
if(NOT EXISTS "${EEGDB_STORAGE_NATIVE_LIBRARY}" OR
   NOT EXISTS "${EEGDB_STORAGE_NATIVE_HEADER}")
  message(FATAL_ERROR "Native library or generated ABI header is missing from ${EEGDB_STORAGE_NATIVE_DIR}")
endif()

add_library(eegdb-storage-c SHARED eegdb_storage.c)
target_compile_features(eegdb-storage-c PRIVATE c_std_11)
target_compile_options(eegdb-storage-c PRIVATE -Wall -Wextra)
target_include_directories(eegdb-storage-c
  PUBLIC "$<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}>"
         "$<INSTALL_INTERFACE:include/eegdb-storage>"
  PRIVATE "${EEGDB_STORAGE_NATIVE_DIR}")
target_link_libraries(eegdb-storage-c PRIVATE "${EEGDB_STORAGE_NATIVE_LIBRARY}")
set_target_properties(eegdb-storage-c PROPERTIES
  OUTPUT_NAME "eegdb-storage-c"
  SUFFIX ".${EEGDB_STORAGE_WRAPPER_EXT}"
  BUILD_RPATH "${EEGDB_STORAGE_NATIVE_DIR}"
  INSTALL_RPATH "${CMAKE_INSTALL_NAME_DIR}")
if(APPLE)
  set_target_properties(eegdb-storage-c PROPERTIES
    INSTALL_NAME_DIR "@rpath"
    BUILD_WITH_INSTALL_NAME_DIR TRUE)
else()
  set_target_properties(eegdb-storage-c PROPERTIES INSTALL_RPATH "$ORIGIN")
endif()

configure_file(eegdb-storage-c.pc.in eegdb-storage-c.pc @ONLY)
configure_package_config_file(eegdb-storage-cConfig.cmake.in
  "${CMAKE_CURRENT_BINARY_DIR}/eegdb-storage-cConfig.cmake"
  INSTALL_DESTINATION "${CMAKE_INSTALL_LIBDIR}/cmake/eegdb-storage-c")
write_basic_package_version_file(
  "${CMAKE_CURRENT_BINARY_DIR}/eegdb-storage-cConfigVersion.cmake"
  VERSION "${PROJECT_VERSION}"
  COMPATIBILITY SameMajorVersion)

install(TARGETS eegdb-storage-c
  LIBRARY DESTINATION "${CMAKE_INSTALL_LIBDIR}")
install(FILES eegdb_storage.h DESTINATION "${CMAKE_INSTALL_INCLUDEDIR}/eegdb-storage")
install(FILES "${EEGDB_STORAGE_NATIVE_LIBRARY}"
  DESTINATION "${CMAKE_INSTALL_LIBDIR}")
install(FILES "${EEGDB_STORAGE_NATIVE_HEADER}"
  DESTINATION "${CMAKE_INSTALL_INCLUDEDIR}/eegdb-storage")
install(FILES "${CMAKE_CURRENT_BINARY_DIR}/eegdb-storage-c.pc"
  DESTINATION "${CMAKE_INSTALL_LIBDIR}/pkgconfig")
install(FILES
  "${CMAKE_CURRENT_BINARY_DIR}/eegdb-storage-cConfig.cmake"
  "${CMAKE_CURRENT_BINARY_DIR}/eegdb-storage-cConfigVersion.cmake"
  DESTINATION "${CMAKE_INSTALL_LIBDIR}/cmake/eegdb-storage-c")
