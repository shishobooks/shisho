idf_component_register(SRCS "diagnostic.cpp" "radio.cpp" "panel.cpp"
    INCLUDE_DIRS "../../common"
    REQUIRES sdk esp_adc esp_driver_i2c esp_driver_gpio esp_driver_spi esp_driver_sdspi
             esp_driver_usb_serial_jtag esp_wifi esp_event esp_netif esp_http_client lwip
             esp_timer esp_psram nvs_flash sdmmc)
