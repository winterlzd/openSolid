cmake_minimum_required(VERSION 3.20)
project(OpenSolidGeometry LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_POSITION_INDEPENDENT_CODE ON)
set(CMAKE_INSTALL_NAME_DIR "@rpath")
set(CMAKE_BUILD_WITH_INSTALL_RPATH ON)
set(CMAKE_INSTALL_RPATH "@loader_path")

find_package(OpenCASCADE 7.9.3 EXACT CONFIG REQUIRED)

add_library(OpenSolidGeometry SHARED src/GeometryBridge.cpp src/GeometryDataExchange.cpp)
target_include_directories(OpenSolidGeometry
    PUBLIC ${CMAKE_CURRENT_SOURCE_DIR}/include
    PRIVATE ${OpenCASCADE_INCLUDE_DIR}
)
set(OPEN_SOLID_OCCT_TOOLKITS
    TKDESTEP TKDEIGES TKXSBase TKDE TKBool TKBO TKPrim TKMesh TKTopAlgo TKGeomAlgo TKShHealing TKBRep TKGeomBase TKG3d TKG2d TKMath TKernel
)
foreach(toolkit IN LISTS OPEN_SOLID_OCCT_TOOLKITS)
    target_link_libraries(OpenSolidGeometry PRIVATE "${OpenCASCADE_LIBRARY_DIR}/lib${toolkit}.dylib")
endforeach()
target_compile_options(OpenSolidGeometry PRIVATE -Wall -Wextra -Wpedantic)
set_target_properties(OpenSolidGeometry PROPERTIES
    OUTPUT_NAME OpenSolidGeometry
    VERSION 1.0.0
    SOVERSION 1
    BUILD_RPATH "${OpenCASCADE_LIBRARY_DIR}"
)

include(CTest)
if(BUILD_TESTING)
    add_executable(GeometryBridgeTests tests/GeometryBridgeTests.cpp)
    target_include_directories(GeometryBridgeTests PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/include)
    target_link_libraries(GeometryBridgeTests PRIVATE OpenSolidGeometry)
    add_test(NAME GeometryBridgeTests COMMAND GeometryBridgeTests)
    set_tests_properties(GeometryBridgeTests PROPERTIES
        ENVIRONMENT "DYLD_LIBRARY_PATH=${OpenCASCADE_LIBRARY_DIR}"
    )
endif()

install(TARGETS OpenSolidGeometry
    LIBRARY DESTINATION lib
    RUNTIME DESTINATION bin
)
install(FILES include/opensolid_geometry.h DESTINATION include)
