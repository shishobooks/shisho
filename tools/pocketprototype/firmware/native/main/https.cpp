// ESP32-S3 QEMU only. No hardware installer or Wi-Fi credentials.
#include "banks.h"
#include "driver/Uc8279cA4Driver.h"
#include <esp_eth.h>
#include <esp_eth_mac_openeth.h>
#include <esp_event.h>
#include <esp_http_client.h>
#include <esp_netif.h>
#include <esp_ota_ops.h>
#include <esp_rom_sys.h>
#include <freertos/FreeRTOS.h>
#include <freertos/event_groups.h>
#include <sys/time.h>

#include "cycle.h"

namespace {
bool connectLab() {
  if (esp_netif_init() != ESP_OK || esp_event_loop_create_default() != ESP_OK) return false;
  esp_netif_config_t net = ESP_NETIF_DEFAULT_ETH();
  auto* iface = esp_netif_new(&net);
  eth_mac_config_t mac = ETH_MAC_DEFAULT_CONFIG();
  eth_phy_config_t phy = ETH_PHY_DEFAULT_CONFIG();
  phy.autonego_timeout_ms = 100;
  esp_eth_config_t cfg = ETH_DEFAULT_CONFIG(esp_eth_mac_new_openeth(&mac), esp_eth_phy_new_dp83848(&phy));
  esp_eth_handle_t eth{};
  auto ready = xEventGroupCreate();
  auto connected = [](void* ctx, esp_event_base_t, int32_t, void*) {
    xEventGroupSetBits(static_cast<EventGroupHandle_t>(ctx), 1);
  };
  return ready && iface && cfg.mac && cfg.phy &&
      esp_eth_driver_install(&cfg, &eth) == ESP_OK &&
      esp_netif_attach(iface, esp_eth_new_netif_glue(eth)) == ESP_OK &&
      esp_event_handler_register(IP_EVENT, IP_EVENT_ETH_GOT_IP, connected, ready) == ESP_OK &&
      esp_eth_start(eth) == ESP_OK &&
      (xEventGroupWaitBits(ready, 1, false, false, pdMS_TO_TICKS(12000)) & 1);
}
}  // namespace

extern "C" void app_main() {
  cycle::Boot boot;
  if (!boot.inspect()) return;
  if (boot.version==3) { esp_rom_printf("HTTPS deliberately unconfirmed\n"); return; }
  if (boot.version==2 && boot.state==ESP_OTA_IMG_VALID) { esp_rom_printf("HTTPS returned v2\n"); return; }
  if (boot.state==ESP_OTA_IMG_PENDING_VERIFY) {
    if (esp_ota_mark_app_valid_cancel_rollback()!=ESP_OK) return;
    esp_rom_printf("HTTPS confirmed\n");
  }
  esp_rom_printf("HTTPS panel=%s\n", freeink::uc8279cA4Driver().controllerName());

  // The host supplies the lab trust anchors separately from the server.
  // A shipping build must pin its own release key and use a verified clock.
  const auto* test = esp_partition_find_first(ESP_PARTITION_TYPE_DATA, ESP_PARTITION_SUBTYPE_DATA_COREDUMP, nullptr);
  char ca[1025]{}, key[257]{};
  if (!test || esp_partition_read(test, 0x100, ca, sizeof ca-1) != ESP_OK ||
      esp_partition_read(test, 0x500, key, sizeof key-1) != ESP_OK) return;
  timeval now{1800000000, 0};
  if (settimeofday(&now, nullptr) != 0 || !connectLab()) {
    esp_rom_printf("HTTPS offline\n");
    return;
  }
  esp_http_client_config_t cfg{};
  cfg.url = "https://10.0.2.2:8443/update";
  cfg.common_name = "update.test";
  cfg.cert_pem = ca;
  cfg.timeout_ms = 10000;
  cfg.disable_auto_redirect = true;
  auto http = esp_http_client_init(&cfg);
  if (!http) return;
  cycle::Staging sink{boot.target,boot.version+1};
  const auto* result = download::receive(http, key, sink, boot.version);
  esp_http_client_cleanup(http);
  esp_rom_printf("HTTPS %s\n", result);
}
