// Flash trial only. Every snapshot is a new file under a fresh run directory.
using trip::Record;
struct State {
  Network net;
  char token[49];
  uint32_t run, original, stage;
  int results[4], elapsed[4], mv[4], soc[4], minimum;
};
RTC_DATA_ATTR State state;
Record record;
enum class Action { create, recover, deliver, clean };
Action action;
int64_t epochMs;
char folder[20];
constexpr Input originals[] = {
#include "paths.inc"
};
bool inventory(uint32_t& result) {
  auto* data = static_cast<uint8_t*>(heap_caps_malloc(4096,MALLOC_CAP_DMA|MALLOC_CAP_INTERNAL));
  if (!data) return false;
  result=0;
  bool ok=true;
  int index=0;
  for (const auto& input : originals) {
    FIL f;
    if (f_open(&f,input.path,FA_READ)!=FR_OK) { ok=false; break; }
    uint32_t hash=0;
    unsigned n=0;
    while (f_tell(&f)<f_size(&f)) {
      if (f_read(&f,data,4096,&n)!=FR_OK || !n) { ok=false; break; }
      hash=esp_rom_crc32_le(hash,data,n);
    }
    if (hash!=input.crc || f_size(&f)!=input.bytes) ok=false;
    if (f_close(&f)!=FR_OK || !ok) { ok=false; break; }
    result=esp_rom_crc32_le(result,reinterpret_cast<uint8_t*>(&hash),sizeof hash);
    ++index;
  }
  heap_caps_free(data);
  printf("TRIP files=%d inventory=%08x match=%d\n",index,unsigned(result),ok);
  return ok && index>=5;
}
void nameFor(char (&path)[40],unsigned seq) {
  snprintf(path,sizeof path,"%s/V%02u.DAT",folder,seq);
}
bool snapshot(unsigned seq,unsigned bytes=sizeof(Record)) {
  char path[40];
  nameFor(path,seq);
  FIL f;
  if (f_open(&f,path,FA_CREATE_NEW|FA_WRITE)!=FR_OK) return false;
  unsigned n=0;
  bool ok=f_write(&f,&record,bytes,&n)==FR_OK && n==bytes && f_sync(&f)==FR_OK;
  if (f_close(&f)!=FR_OK || !ok || f_open(&f,path,FA_READ)!=FR_OK) return false;
  Record check{};
  ok=f_size(&f)==bytes && f_read(&f,&check,sizeof check,&n)==FR_OK &&
     n==bytes && !memcmp(&record,&check,n);
  return f_close(&f)==FR_OK && ok;
}
bool saveVisit(unsigned start,unsigned seconds,unsigned spine,unsigned offset,unsigned element) {
  return record.add((epochMs+start)/1000,seconds,spine,offset,element) && snapshot(record.generation);
}
bool savePosition(unsigned spine,unsigned offset,unsigned element) {
  if (record.count!=4) return false;
  if (!record.position(spine,offset,element)) return false;
  return snapshot(5) && snapshot(6,137);
}
bool recover() {
  record.begin(state.run,files[0].crc,state.original);
  for (unsigned i=1;i<=7;++i) {
    char path[40];
    nameFor(path,i);
    FIL f;
    auto rc=f_open(&f,path,FA_READ);
    if (rc==FR_NO_FILE && i==7) break;
    if (rc!=FR_OK) return false;
    Record next{};
    unsigned got=0;
    bool ok=f_size(&f)<=sizeof next && f_read(&f,&next,sizeof next,&got)==FR_OK;
    if (f_close(&f)!=FR_OK || !ok) return false;
    if (i==6 && (got!=137 || memcmp(&record,&next,got))) return false;
    if (trip::accept(record,next,got)!=(i!=6)) return false;
  }
  printf("TRIP restored=%u count=%u pending=%d spine=%u offset=%u digest=%08x\n",
         unsigned(record.generation),unsigned(record.count),!record.acked,
         unsigned(record.spine),unsigned(record.offset),unsigned(record.crc));
  return record.count==4 && record.generation==5+record.acked;
}
extern const char certificate[] asm("_binary_server_pem_start");
int postVisit() {
  char url[80], auth[64], expected[32];
  snprintf(url,sizeof url,"https://%s:%d/trip",state.net.host,state.net.port);
  snprintf(auth,sizeof auth,"Bearer %s",state.token);
  snprintf(expected,sizeof expected,"%08x-%08x",unsigned(record.run),unsigned(record.crc));
  esp_http_client_config_t cfg{};
  cfg.url=url;
  cfg.cert_pem=certificate;
  cfg.common_name="trip.test";
  cfg.method=HTTP_METHOD_POST;
  cfg.timeout_ms=7000;
  cfg.disable_auto_redirect=true;
  auto client=esp_http_client_init(&cfg);
  if (!client) return 0;
  char response[32]{};
  int status=0;
  if (esp_http_client_set_header(client,"Authorization",auth)==ESP_OK &&
      esp_http_client_set_header(client,"Content-Type","application/octet-stream")==ESP_OK &&
      esp_http_client_open(client,sizeof record)==ESP_OK &&
      esp_http_client_write(client,reinterpret_cast<const char*>(&record),sizeof record)==sizeof record) {
    auto n=esp_http_client_fetch_headers(client);
    status=esp_http_client_get_status_code(client);
    if (status==200 && (n!=17 || esp_http_client_read_response(client,response,17)!=17 ||
        strcmp(response,expected))) status=0;
  }
  esp_http_client_cleanup(client);
  return status;
}
bool runMounted() {
  uint32_t inventoryCRC=0;
  if (card.csd.capacity!=30720000 || !state.run) return false;
  snprintf(folder,sizeof folder,"/S%08X",unsigned(state.run));
  if (action==Action::create) {
    if (!inventory(inventoryCRC) || f_mkdir(folder)!=FR_OK) return false;
    state.original=inventoryCRC;
    record.begin(state.run,files[0].crc,inventoryCRC);
    return navigate();
  }
  if (!recover()) return false;
  if (action==Action::deliver) {
    if (record.acked || state.stage>=4) return false;
    auto begin=esp_timer_get_time();
    int result=state.stage ? connectedRequest(state.net,postVisit) : offlineAttempt();
    state.elapsed[state.stage]=(esp_timer_get_time()-begin)/1000;
    state.results[state.stage]=result;
    if (result==200 && (!record.acknowledge(state.run,record.crc) || !snapshot(7))) return false;
    return true;
  }
  if (!inventory(inventoryCRC) || inventoryCRC!=state.original) return false;
  if (action==Action::clean) {
    if (!record.acked) return false;
    for (unsigned i=1;i<=7;++i) {
      char path[40];
      nameFor(path,i);
      if (f_unlink(path)!=FR_OK) return false;
    }
    if (f_unlink(folder)!=FR_OK || !inventory(inventoryCRC) || inventoryCRC!=state.original) return false;
  }
  return true;
}

pocket::Battery gaugeSample(int* rawSOC=nullptr) {
  i2c_master_bus_config_t cfg{};
  cfg.i2c_port=I2C_NUM_0;
  cfg.sda_io_num=GPIO_NUM_2;
  cfg.scl_io_num=GPIO_NUM_1;
  cfg.clk_source=I2C_CLK_SRC_DEFAULT;
  cfg.glitch_ignore_cnt=7;
  cfg.flags.enable_internal_pullup=true;
  i2c_master_bus_handle_t bus;
  if (i2c_new_master_bus(&cfg,&bus)!=ESP_OK) return {0,-1};
  i2c_device_config_t dev{};
  dev.device_address=0x62;
  dev.scl_speed_hz=400000;
  i2c_master_dev_handle_t handle;
  pocket::Battery b{0,-1};
  if (i2c_master_bus_add_device(bus,&dev,&handle)==ESP_OK) {
    uint8_t reg=2,raw[4],mode;
    if (i2c_master_transmit_receive(handle,&reg,1,raw,4,40)==ESP_OK) {
      reg=10;
      if (i2c_master_transmit_receive(handle,&reg,1,&mode,1,40)==ESP_OK)
        b=pocket::gauge(raw,mode);
      if (rawSOC && b.percent>=0) *rawSOC=raw[2]*256+raw[3];
    }
    i2c_master_bus_rm_device(handle);
  }
  i2c_del_master_bus(bus);
  return b;
}
struct GaugeLog {
  struct Point { int mv, level, code, cost; int64_t clock; } points[19];
  unsigned count;
  bool active, overnight, pending, parked;
};
RTC_DATA_ATTR GaugeLog powerLog;

void sleepTrial(int seconds) {
  fflush(stdout);
  for (auto pin:{GPIO_NUM_4,GPIO_NUM_6,GPIO_NUM_13,GPIO_NUM_3}) {
    gpio_set_level(pin,pin==GPIO_NUM_3 ? 0 : 1);
    gpio_set_direction(pin,GPIO_MODE_OUTPUT);
    ESP_ERROR_CHECK(gpio_hold_en(pin));
  }
  ESP_ERROR_CHECK(esp_sleep_enable_timer_wakeup(uint64_t(seconds)*1000000));
  gpio_deep_sleep_hold_en();
  esp_deep_sleep_start();
}

int64_t wallMillis() {
  timeval t{};
  gettimeofday(&t,nullptr);
  return int64_t(t.tv_sec)*1000+t.tv_usec/1000;
}

// Wait for USB without running the CPU all morning. These poll wakes are
// outside the recorded window. The host must allow for USB enumeration.
void parkAfterTrial() {
  powerLog.active=false;
  powerLog.parked=!usb_serial_jtag_is_connected();
  if (powerLog.parked) sleepTrial(60);
}

// Sample after a rest to reduce voltage sag. The gauge reports SOC in
// 1/256 percent steps. It is not an inline current or energy meter.
void measure() {
  using namespace trip;
  if (powerLog.count>=19) return;
  vTaskDelay(pdMS_TO_TICKS(250));
  int raw=-1;
  auto b=gaugeSample(&raw);
  Phase mode=phase(powerLog.count,usb_serial_jtag_is_connected(),b.percent);
  auto& row=powerLog.points[powerLog.count++];
  row.clock=wallMillis();
  row.level=raw;
  row.mv=b.mv;
  if (powerLog.overnight) {
    if (mode==Phase::settle) sleepTrial(20);
    if (mode==Phase::done || powerLog.count<2) return parkAfterTrial();
    const auto index=powerLog.count-2;
    const auto step=nightStep(index,powerLog.pending,false,b.percent);
    if (step.radio) {
      int64_t start=esp_timer_get_time();
      row.code=offlineAttempt();
      row.cost=(esp_timer_get_time()-start)/1000;
    }
    const auto next=nightStep(index+1,powerLog.pending,false,b.percent);
    if (next.at<0) return parkAfterTrial();
    const auto left=powerLog.points[1].clock+1000LL*next.at-wallMillis();
    if (left<=0 || left>8*3600*1000LL) return parkAfterTrial();
    sleepTrial(int((left+999)/1000));
    return;
  }
  if (mode==Phase::settle) sleepTrial(20);
  if (mode==Phase::baseline) sleepTrial(120);
  if (mode==Phase::absent || mode==Phase::join) {
    int64_t start=esp_timer_get_time();
    row.code=mode==Phase::absent ? offlineAttempt() : connectedRequest(state.net,[](){ return 1; });
    row.cost=(esp_timer_get_time()-start)/1000;
    sleepTrial(6);
  }
  state.net={};
  powerLog.active=false;
}
bool armPower(bool overnight=false, bool pending=false) {
  auto soc=gaugeSample().percent;
  if (!usb_serial_jtag_is_connected() || soc<=25 || state.run) return false;
  if (overnight) {
    if (soc>90) return false;
    state={};
  } else if (!state.net.ready()) return false;
  puts("TRIP armed");
  fflush(stdout);
  int gone=0;
  for (int i=0;i<3600;++i) {
    vTaskDelay(pdMS_TO_TICKS(50));
    gone=usb_serial_jtag_is_connected() ? 0 : gone+1;
    if (gone>=15) {
      powerLog={};
      powerLog.active=true;
      powerLog.overnight=overnight;
      powerLog.pending=pending;
      measure();
      break;
    }
  }
  state.net={};
  return false;
}

bool attemptTrip() {
  unsigned i=state.stage;
  if (!state.net.ready() || strlen(state.token)!=48 || i>=4) return false;
  auto b=gaugeSample();
  if (b.percent<=15) return false;
  state.mv[i]=b.mv;
  state.soc[i]=b.percent;
  action=Action::deliver;
  if (!storage()) return false;
  ++state.stage;
  int low=heap_caps_get_minimum_free_size(MALLOC_CAP_INTERNAL|MALLOC_CAP_8BIT);
  if (!state.minimum || low<state.minimum) state.minimum=low;
  if (record.acked || state.stage>=4) {
    state.net={};
    memset(state.token,0,sizeof state.token);
    return record.acked;
  }
  int seconds=10<<i;
  printf("TRIP sleep=%d stage=%u pending=1\n",seconds,i);
  sleepTrial(seconds);
  return false;
}
void reportTrip() {
  auto b=gaugeSample();
  printf("TRIP status mv=%d soc=%d boot=%d stage=%u min=%d\n",b.mv,b.percent,
         int(esp_reset_reason()),unsigned(state.stage),state.minimum);
  for (unsigned i=0;i<state.stage && i<4;++i)
    printf("TRIP attempt=%u result=%d ms=%d mv=%d soc=%d\n",
           i,state.results[i],state.elapsed[i],state.mv[i],state.soc[i]);
}
bool commandTrip(const char* s) {
  unsigned id, original, utc;
  int port;
  char host[16];
  if (!strcmp(s,"battery")) return armPower();
  if (!strcmp(s,"night-idle")) return armPower(true,false);
  if (!strcmp(s,"night-retry")) return armPower(true,true);
  if (!strcmp(s,"samples")) {
    for (unsigned i=0;i<powerLog.count && i<19;++i) {
      const auto& r=powerLog.points[i];
      printf("TRIP sample=%u time=%lld mv=%d level=%d code=%d ms=%d\n",i,r.clock,r.mv,r.level,r.code,r.cost);
    }
    return true;
  }
  if (!strcmp(s,"status")) { reportTrip(); return true; }
  if (sscanf(s,"create %8x %u",&id,&utc)==2 && id && utc>=1600000000 && !state.run) {
    if (gaugeSample().percent<=25) return false;
    state.run=id;
    epochMs=int64_t(utc)*1000-esp_timer_get_time()/1000;
    action=Action::create;
    return storage();
  }
  if (sscanf(s,"recover %8x %8x",&id,&original)==2 && id && !state.run) {
    state.run=id;
    state.original=original;
    action=Action::recover;
    return storage();
  }
  if (!strcmp(s,"check") || !strcmp(s,"clean")) {
    action=!strcmp(s,"clean") ? Action::clean : Action::recover;
    return storage();
  }
  if (!strncmp(s,"ssid ",5) && strlen(s+5)<=32 && s[5]) {
    strcpy(state.net.ssid,s+5);
    return true;
  }
  if (!strncmp(s,"key ",4) && strlen(s+4)>=8 && strlen(s+4)<=63) {
    strcpy(state.net.key,s+4);
    return true;
  }
  if (!strncmp(s,"token ",6) && strlen(s+6)==48) {
    strcpy(state.token,s+6);
    return true;
  }
  if (sscanf(s,"target %15s %5d %u",host,&port,&utc)==3 && pocket::validTarget(host,port) && utc>=1600000000) {
    strcpy(state.net.host,host);
    state.net.port=port;
    timeval stamp{time_t(utc),0};
    return settimeofday(&stamp,nullptr)==0;
  }
  if (!strcmp(s,"go")) return attemptTrip();
  if (!strcmp(s,"clear")) { state={}; return true; }
  return false;
}
extern "C" void app_main() {
  gpio_set_level(GPIO_NUM_4,1);
  gpio_set_direction(GPIO_NUM_4,GPIO_MODE_OUTPUT);
  gpio_deep_sleep_hold_dis();
  gpio_hold_dis(GPIO_NUM_4);
  gpio_hold_dis(GPIO_NUM_6);
  gpio_hold_dis(GPIO_NUM_13);
  gpio_hold_dis(GPIO_NUM_3);
  if (esp_sleep_get_wakeup_cause()==ESP_SLEEP_WAKEUP_TIMER) {
    if (powerLog.parked) {
      vTaskDelay(pdMS_TO_TICKS(1000));
      parkAfterTrial();
    } else if (powerLog.active) measure();
    else {
      bool ok=attemptTrip();
      printf("TRIP timer_done=%d\n",ok);
    }
  }
  char line[112]{};
  unsigned n=0;
  for (;;) {
    uint8_t buf[64];
    int got=usb_serial_jtag_ll_read_rxfifo(buf,sizeof buf);
    for (int i=0;i<got;++i) {
      if (buf[i]=='\n' || buf[i]=='\r') {
        if (n) {
          bool ok=n<sizeof line && commandTrip(line);
          memset(line,0,sizeof line);
          n=0;
          printf("TRIP ok=%d\n",ok);
          fflush(stdout);
        }
      } else if (n<sizeof line) line[n++]=buf[i];
    }
    vTaskDelay(1);
  }
}
