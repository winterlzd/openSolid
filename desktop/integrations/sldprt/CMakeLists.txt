cmake_minimum_required(VERSION 3.20)
project(openSolidPartReader LANGUAGES C)

# Standalone Windows/Linux reader. Only the interpreter core is linked. In
# particular the OS, std and module-loader bindings of the JS CLI are absent.
include(FetchContent)
set(QJS_ENABLE_INSTALL OFF CACHE BOOL "" FORCE)
set(QJS_BUILD_LIBC OFF CACHE BOOL "" FORCE)
FetchContent_Declare(quickjs
    URL https://codeload.github.com/quickjs-ng/quickjs/tar.gz/d7215b0ad3fc2c562e8317fd9bca058fd4863804
    URL_HASH SHA256=a49defe70cbcae9226d9fac025af116e87ebae2440dcff1ca3c80b79e1cdef0b)
FetchContent_MakeAvailable(quickjs)
add_executable(opensolid-sldprt main.c)
target_include_directories(opensolid-sldprt PRIVATE "${CMAKE_CURRENT_BINARY_DIR}")
target_link_libraries(opensolid-sldprt PRIVATE qjs)
if(MSVC)
    target_compile_definitions(opensolid-sldprt PRIVATE _CRT_SECURE_NO_WARNINGS)
    target_link_options(opensolid-sldprt PRIVATE /STACK:8388608)
endif()
install(TARGETS opensolid-sldprt RUNTIME DESTINATION .)
install(FILES "${quickjs_SOURCE_DIR}/LICENSE" DESTINATION . RENAME QuickJS-LICENSE.txt)
