#pragma once
#include "sleep.h"

struct Network {
  char ssid[33], key[64], host[16];
  int port;
  bool ready() const {
    return ssid[0] && key[0] && pocket::validTarget(host, port);
  }
};

bool upload(const Network& net, uint32_t id);
void memory(const char* stage);
void showPanel(const char* status, pocket::Battery battery, const pocket::Trial& trial);
void idlePanel();
void sleepPanel();
int offlineAttempt();
int localAttempt(uint32_t id, int response);
#ifdef A4_TRIP
int connectedRequest(const Network& net, int (*request)());
#endif
