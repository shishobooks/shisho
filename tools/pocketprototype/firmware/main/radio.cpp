#include "hardware.h"

#include <esp_event.h>
#include <esp_http_client.h>
#include <esp_log.h>
#include <esp_netif.h>
#include <esp_wifi.h>
#include <freertos/FreeRTOS.h>
#include <freertos/event_groups.h>
#include <cstring>
#include <lwip/sockets.h>
#include <esp_random.h>

namespace {
constexpr EventBits_t connected = 1, failed = 2;
EventGroupHandle_t wifiEvents;
bool initialized;

void onEvent(void*, esp_event_base_t event, int32_t, void*) {
  xEventGroupSetBits(wifiEvents, event == IP_EVENT ? connected : failed);
}

bool setup() {
  if (initialized) return true;
  wifiEvents = xEventGroupCreate();
  if (!wifiEvents || esp_netif_init() != ESP_OK || esp_event_loop_create_default() != ESP_OK ||
      !esp_netif_create_default_wifi_sta()) return false;
  wifi_init_config_t config = WIFI_INIT_CONFIG_DEFAULT();
  config.nvs_enable = 0;
  esp_log_level_set("wifi", ESP_LOG_WARN);
  if (esp_wifi_init(&config) != ESP_OK ||
      esp_wifi_set_storage(WIFI_STORAGE_RAM) != ESP_OK ||
      esp_wifi_set_mode(WIFI_MODE_STA) != ESP_OK ||
      esp_event_handler_register(IP_EVENT, IP_EVENT_STA_GOT_IP, onEvent, nullptr) != ESP_OK ||
      esp_event_handler_register(WIFI_EVENT, WIFI_EVENT_STA_DISCONNECTED, onEvent, nullptr) != ESP_OK)
    return false;
  initialized = true;
  return true;
}

// Disposable LAN endpoint only. The request has a synthetic event ID and
// duration. No user, book, server token, or network credentials are sent.
int sendVisit(const Network& net, uint32_t id) {
  char url[80];
  snprintf(url, sizeof url, "http://%s:%d/probe/%08lx/37", net.host, net.port, (unsigned long)id);
  esp_http_client_config_t config{};
  config.url = url;
  config.method = HTTP_METHOD_POST;
  config.timeout_ms = 3500;
  config.disable_auto_redirect = true;
  auto client = esp_http_client_init(&config);
  if (!client) return false;
  esp_http_client_set_header(client, "Content-Length", "0");
  auto result = esp_http_client_perform(client);
  int status = esp_http_client_get_status_code(client);
  memory("http");
  esp_http_client_cleanup(client);
  printf("post=%s http=%d\n", esp_err_to_name(result), status);
  return result == ESP_OK ? status : 0;
}
}  // namespace

static int connectAndPost(const Network& net, uint32_t id, bool offline, int (*request)() = nullptr) {
  if (!setup()) return 0;
  wifi_config_t config{};
  memcpy(config.sta.ssid, net.ssid, strlen(net.ssid));
  memcpy(config.sta.password, net.key, strlen(net.key));
  config.sta.threshold.authmode = WIFI_AUTH_WPA2_PSK;
  config.sta.pmf_cfg.capable = true;
  xEventGroupClearBits(wifiEvents, connected | failed);
  if (esp_wifi_set_config(WIFI_IF_STA, &config) != ESP_OK || esp_wifi_start() != ESP_OK)
    return false;
  int result = 0;
  if (esp_wifi_set_max_tx_power(60) == ESP_OK && esp_wifi_connect() == ESP_OK) {
    auto bits = xEventGroupWaitBits(wifiEvents, connected | failed, pdTRUE, pdFALSE, pdMS_TO_TICKS(9000));
    memory("wifi");
    if (bits & connected) {
      if (request) result = request();
      else if (!offline) result = sendVisit(net, id);
    } else {
      printf("wifi=%s\n", bits & failed ? "unavailable" : "timeout");
      if (bits & failed) result = -1;
    }
  }
  esp_wifi_stop();
  return result;
}

bool upload(const Network& net, uint32_t id) {
  return net.ready() && connectAndPost(net, id, false) == 204;
}

int offlineAttempt() {
  Network net{};
  snprintf(net.ssid, sizeof net.ssid, "pocket-absent-%08lx", (unsigned long)esp_random());
  snprintf(net.key, sizeof net.key, "%08lx%08lx", (unsigned long)esp_random(), (unsigned long)esp_random());
  return connectAndPost(net, 0, true);
}

namespace {
// One local POST per boot. Never expose the receiver to a LAN interface.
// The arguments survive even if a caller times out before the task exits.
struct LocalReply {
  int listener, code;
  uint32_t id;
};
LocalReply reply;

void receiveLocal(void*) {
  int client = accept(reply.listener, nullptr, nullptr);
  close(reply.listener);
  if (client >= 0) {
    timeval timeout{2, 0};
    setsockopt(client, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof timeout);
    char expected[64], request[512]{};
    snprintf(expected, sizeof expected, "POST /probe/%08lx/37 HTTP/1.1\r\n", (unsigned long)reply.id);
    size_t used = 0;
    while (used < sizeof request - 1) {
      int got = recv(client, request + used, sizeof request - 1 - used, 0);
      if (got <= 0) break;
      used += got;
      if (strstr(request, "\r\n\r\n")) {
        if (!strncmp(request, expected, strlen(expected))) {
          const char* response = reply.code == 204
            ? "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n"
            : "HTTP/1.1 503 Unavailable\r\nContent-Length: 0\r\nConnection: close\r\n\r\n";
          send(client, response, strlen(response), 0);
        }
        break;
      }
    }
    close(client);
  }
  vTaskDelete(nullptr);
}
}  // namespace

int localAttempt(uint32_t id, int response) {
  if (esp_netif_init() != ESP_OK) return 0;
  int fd = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
  if (fd < 0) return 0;
  sockaddr_in addr{};
  addr.sin_family = AF_INET;
  addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
  socklen_t length = sizeof addr;
  timeval timeout{4, 0};
  reply = {fd, response, id};
  if (setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof timeout) ||
      bind(fd, (sockaddr*)&addr, length) || listen(fd, 1) ||
      getsockname(fd, (sockaddr*)&addr, &length) ||
      xTaskCreate(receiveLocal, "local", 4096, nullptr, 6, nullptr) != pdPASS) {
    close(fd);
    return 0;
  }
  Network net{};
  strcpy(net.host, "127.0.0.1");
  net.port = ntohs(addr.sin_port);
  return sendVisit(net, id);
}

#ifdef A4_TRIP
int connectedRequest(const Network& net, int (*request)()) {
  return net.ready() ? connectAndPost(net,0,false,request) : 0;
}
#endif

#ifdef A4_TRIP
void memory(const char* stage) {
  printf("TRIP heap_stage=%s internal=%u\n",stage,unsigned(esp_get_free_internal_heap_size()));
}
#endif
