cmake_minimum_required(VERSION 3.20)
project(openSolidExchange LANGUAGES CXX)
find_package(OpenCASCADE 7.9.3 EXACT CONFIG REQUIRED)

add_executable(opensolid-occt
    worker.cpp
    step_writer.cpp
    step_conics.cpp
    assembly.cpp
    assembly_check.cpp
    measure.cpp
    assembly_read.cpp
    assembly_style.cpp
    assembly_material.cpp
    operations.cpp
    affine.cpp
    body_edit.cpp
    face_draft.cpp
    convex_draft.cpp
    direct_faces.cpp
    dome.cpp
    rib.cpp
    imprint.cpp
    thread.cpp
    frame_sweep.cpp
    detail.cpp
    root_fillet.cpp
    station_fillet.cpp
    shell.cpp
    surfaces.cpp
    patch_area.cpp
    patch_moments.cpp
    pipe.cpp
    spline.cpp
    faceted_strip.cpp
    GeometryBridge.cpp
    GeometryDataExchange.cpp)
target_compile_features(opensolid-occt PRIVATE cxx_std_17)
target_include_directories(opensolid-occt PRIVATE "${CMAKE_CURRENT_LIST_DIR}")
target_include_directories(opensolid-occt SYSTEM PRIVATE "${OpenCASCADE_INCLUDE_DIR}")
target_link_libraries(opensolid-occt PRIVATE TKDESTEP TKXCAF TKCAF TKLCAF TKCDF TKDEIGES TKXSBase TKDE TKBool TKBO
    TKFillet TKOffset TKPrim TKMesh TKTopAlgo TKGeomAlgo TKShHealing TKBRep TKGeomBase TKG3d TKG2d TKMath TKernel)
if(MSVC)
    target_compile_options(opensolid-occt PRIVATE /utf-8 /EHsc)
    # OCCT walks long sewn strips recursively. The MSVC default (1 MiB)
    # overflows on the 4,097-patch STEP round trip. Reserve address space
    # for the worker's main stack without committing it up front.
    target_link_options(opensolid-occt PRIVATE /STACK:33554432)
    target_compile_definitions(opensolid-occt PRIVATE NOMINMAX _USE_MATH_DEFINES)
else()
    target_compile_options(opensolid-occt PRIVATE -Wall -Wextra)
endif()
if(APPLE)
    # Link with the final rpath. Reinstalling a signed, already staged
    # executable must not attempt to replace its old build paths again.
    set_target_properties(opensolid-occt PROPERTIES
        BUILD_WITH_INSTALL_RPATH ON INSTALL_RPATH "@loader_path")
elseif(UNIX)
    # The bundled OCCT libraries depend on siblings in this same directory.
    target_link_options(opensolid-occt PRIVATE "-Wl,--disable-new-dtags")
    set_target_properties(opensolid-occt PROPERTIES INSTALL_RPATH "$ORIGIN")
endif()
install(TARGETS opensolid-occt RUNTIME DESTINATION .)
