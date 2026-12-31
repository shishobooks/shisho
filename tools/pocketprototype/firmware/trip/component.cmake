idf_component_register(SRCS "card.cpp" "radio.cpp"
  PRIV_INCLUDE_DIRS "/sdk/libs/display/FreeInkDisplay/src/driver"
  REQUIRES sdk esp_driver_gpio esp_driver_spi esp_driver_i2c esp_driver_sdspi sdmmc esp_psram esp_timer
           fatfs esp_wifi esp_event esp_netif esp_http_client lwip esp_driver_usb_serial_jtag)
target_compile_definitions(${COMPONENT_LIB} PRIVATE A4_TRIP=1 A4_READER=1 A4_REPLAY=1)
set(font /sdk/libs/font/FreeInkFont)
target_include_directories(${COMPONENT_LIB} PRIVATE "${font}/third_party/freetype/include")
target_compile_definitions(${COMPONENT_LIB} PRIVATE A4_CARD=1 FREEINK_FONT_ENABLE_AUTOHINT=1)
target_sources(${COMPONENT_LIB} PRIVATE "${font}/src/FtFont.cpp")
foreach(part ftbase ftsystem ftinit ftmm ftdebug sfnt truetype smooth autofit)
    target_sources(${COMPONENT_LIB} PRIVATE "${font}/src/freetype/ft_${part}.c")
endforeach()
target_compile_options(${COMPONENT_LIB} PRIVATE $<$<COMPILE_LANGUAGE:CXX>:-fno-access-control> $<$<COMPILE_LANGUAGE:C>:-Wno-error=dangling-pointer>)
target_include_directories(${COMPONENT_LIB} PRIVATE ".")
target_compile_definitions(${COMPONENT_LIB} PRIVATE FT_CONFIG_OPTIONS_H="ft-trial.h")
target_add_binary_data(${COMPONENT_LIB} "server.pem" TEXT)
