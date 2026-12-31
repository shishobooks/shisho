#pragma once
#include "banks.h"
#include "download.h"
#include "driver/Uc8279cA4Driver.h"
#include <driver/gpio.h>
#include <esp_event.h>
#include <esp_netif.h>
#include <esp_ota_ops.h>
#include <esp_timer.h>
#include <esp_wifi.h>
#include <freertos/FreeRTOS.h>
#include <freertos/event_groups.h>
#include <hal/usb_serial_jtag_ll.h>
#include <lwip/inet.h>
#include <sys/time.h>
#include <cstdio>

#if !CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG || CONFIG_ESP_WIFI_NVS_ENABLED || CONFIG_ESP_PHY_CALIBRATION_AND_DATA_STORAGE || defined(SHISHO_EMULATOR)
#error "Wi-Fi trial requires USB and volatile radio state"
#endif

namespace {
// Credentials and both public keys arrive only over USB after boot.
struct Session {
  uint8_t ssid[32], password[64], ip[4];
  uint16_t port;
  char ca[1024], key[256], token[34];
};
static_assert(sizeof(Session) == 1416);
Session session{};

bool provision() {
  printf("WIFI ready %u\n", unsigned(sizeof session));
  fflush(stdout);
  unsigned got = 0;
  const auto until = esp_timer_get_time()+30000000;
  while (got < sizeof session && esp_timer_get_time() < until) {
    unsigned n = usb_serial_jtag_ll_read_rxfifo(reinterpret_cast<uint8_t*>(&session)+got,
                                                std::min<unsigned>(64, sizeof session-got));
    got += n;
    if (!n) vTaskDelay(1);
  }
  auto* ip = session.ip;
  return got == sizeof session && session.ssid[0] && session.password[0] && !session.password[63] &&
      session.port && !session.ca[1023] && !session.key[255] &&
      strnlen(session.token, sizeof session.token) == 32 && strspn(session.token,"0123456789abcdef") == 32 &&
      (ip[0] == 10 || (ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31) || (ip[0] == 192 && ip[1] == 168));
}

bool connectTrial() {
  if (esp_netif_init() != ESP_OK || esp_event_loop_create_default() != ESP_OK ||
      !esp_netif_create_default_wifi_sta()) return false;
  wifi_init_config_t init = WIFI_INIT_CONFIG_DEFAULT();
  init.nvs_enable = 0;
  wifi_config_t cfg{};
  memcpy(cfg.sta.ssid, session.ssid, sizeof cfg.sta.ssid);
  memcpy(cfg.sta.password, session.password, sizeof cfg.sta.password);
  cfg.sta.threshold.authmode = WIFI_AUTH_WPA2_PSK;
  cfg.sta.pmf_cfg.capable = true;
  auto group = xEventGroupCreate();
  auto connected = [](void* ctx, esp_event_base_t, int32_t, void*) {
    xEventGroupSetBits(static_cast<EventGroupHandle_t>(ctx), 1);
  };
  return group && esp_wifi_init(&init) == ESP_OK &&
      esp_wifi_set_storage(WIFI_STORAGE_RAM) == ESP_OK && esp_wifi_set_mode(WIFI_MODE_STA) == ESP_OK &&
      esp_event_handler_register(IP_EVENT, IP_EVENT_STA_GOT_IP, connected, group) == ESP_OK &&
      esp_wifi_set_config(WIFI_IF_STA, &cfg) == ESP_OK && esp_wifi_start() == ESP_OK &&
      esp_wifi_set_max_tx_power(60) == ESP_OK && esp_wifi_connect() == ESP_OK &&
      (xEventGroupWaitBits(group, 1, false, false, pdMS_TO_TICKS(10000)) & 1);
}

esp_http_client_handle_t openTrial() {
  auto* ip = session.ip;
  char url[72];
  snprintf(url, sizeof url, "https://%u.%u.%u.%u:%u/update", ip[0],ip[1],ip[2],ip[3],session.port);
  esp_http_client_config_t cfg{};
  cfg.url = url;
  cfg.common_name = "update.test";
  cfg.cert_pem = session.ca;
  cfg.disable_auto_redirect = true;
  cfg.timeout_ms = 8000;
  auto http = esp_http_client_init(&cfg);
  if (!http) return nullptr;
  char auth[48];
  snprintf(auth, sizeof auth, "Bearer %s", session.token);
  if (esp_http_client_set_header(http, "Authorization", auth) != ESP_OK) {
    esp_http_client_cleanup(http);
    return nullptr;
  }
  return http;
}
}  // namespace
