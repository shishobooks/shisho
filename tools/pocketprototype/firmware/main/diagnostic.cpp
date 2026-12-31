// Local A4 bring-up only. The timer branch never initializes the panel or SD.
#include "hardware.h"
#include "../bench.h"
#include <BoardConfig.h>
#include <driver/i2c_master.h>
#include <driver/rtc_io.h>
#include <driver/sdspi_host.h>
#include <driver/spi_master.h>
#include <esp_heap_caps.h>
#include <esp_adc/adc_oneshot.h>
#include <esp_adc/adc_cali_scheme.h>
#include <hal/usb_serial_jtag_ll.h>
#include <sys/time.h>
#include <esp_random.h>
#include <esp_sleep.h>
#include <esp_system.h>
#include <esp_timer.h>
#include <sdmmc_cmd.h>
#include <cstring>

namespace {
constexpr gpio_num_t latch = GPIO_NUM_4, up = GPIO_NUM_5, down = GPIO_NUM_7, power = GPIO_NUM_8;
constexpr gpio_num_t rail = GPIO_NUM_6, touchReset = GPIO_NUM_3, displayReset = GPIO_NUM_13;
enum class Profile : uint8_t { unknown, switched, legacy };
enum class Wake : uint8_t { manual, once, upload, bench };

// Plain data only. No constructors or pointers to non-retained memory.
struct Retained {
  pocket::Bench bench;
  Network network;
  pocket::Trial trial;
  Profile profile;
  Wake wake;
  int timerWakes;
  int lastAttemptMs;
  int64_t sleptAt;
  int lastTimerMs;
  int minimumInternal;
};
RTC_DATA_ATTR Retained state;
i2c_master_bus_handle_t bus;
i2c_master_dev_handle_t gauge;
bool displayed;

void output(gpio_num_t pin, int value) {
  gpio_set_level(pin, value);
  gpio_set_direction(pin, GPIO_MODE_OUTPUT);
  gpio_hold_dis(pin);
}

void hold(gpio_num_t pin, int value) {
  output(pin, value);
  ESP_ERROR_CHECK(gpio_hold_en(pin));
}

void input(gpio_num_t pin, gpio_pull_mode_t mode) {
  gpio_set_direction(pin, GPIO_MODE_INPUT);
  gpio_set_pull_mode(pin, mode);
}

bool present(int address) {
  return bus && i2c_master_probe(bus, address, 30) == ESP_OK;
}

void initBus() {
  i2c_master_bus_config_t cfg{};
  cfg.i2c_port = I2C_NUM_0;
  cfg.sda_io_num = GPIO_NUM_2;
  cfg.scl_io_num = GPIO_NUM_1;
  cfg.clk_source = I2C_CLK_SRC_DEFAULT;
  cfg.glitch_ignore_cnt = 7;
  cfg.flags.enable_internal_pullup = true;
  if (i2c_new_master_bus(&cfg, &bus) != ESP_OK) return;
  for (int i = 0; i < 5; ++i) {
    if (present(0x62)) {
      state.profile = Profile::switched;
      i2c_device_config_t dev{};
      dev.device_address = 0x62;
      dev.scl_speed_hz = 400000;
      i2c_master_bus_add_device(bus, &dev, &gauge);
      break;
    }
    delay(2);
  }
}

pocket::Battery legacyBattery() {
  output(rail, 1);
  delay(15);
  adc_oneshot_unit_init_cfg_t unit{};
  unit.unit_id = ADC_UNIT_1;
  adc_oneshot_unit_handle_t adc;
  if (adc_oneshot_new_unit(&unit, &adc) != ESP_OK) return {0, -1};
  adc_oneshot_chan_cfg_t channel{};
  channel.atten = ADC_ATTEN_DB_12;
  channel.bitwidth = ADC_BITWIDTH_DEFAULT;
  adc_cali_curve_fitting_config_t cfg{};
  cfg.unit_id = unit.unit_id;
  cfg.chan = ADC_CHANNEL_9;  // GPIO10 on S3.
  cfg.atten = channel.atten;
  cfg.bitwidth = channel.bitwidth;
  adc_cali_handle_t cal;
  int mv = 0;
  if (adc_oneshot_config_channel(adc, cfg.chan, &channel) == ESP_OK &&
      adc_cali_create_scheme_curve_fitting(&cfg, &cal) == ESP_OK) {
    int samples[5]{};
    for (int& sample : samples) {
      int raw;
      if (adc_oneshot_read(adc, cfg.chan, &raw) == ESP_OK)
        adc_cali_raw_to_voltage(cal, raw, &sample);
    }
    std::sort(samples, samples + 5);
    mv = samples[2];
    adc_cali_delete_scheme_curve_fitting(cal);
  }
  adc_oneshot_del_unit(adc);
  return pocket::legacyVoltage(mv);
}

pocket::Battery battery() {
  if (state.profile == Profile::legacy) return legacyBattery();
  uint8_t regs[4], mode, reg = 2;
  if (gauge && i2c_master_transmit_receive(gauge, &reg, 1, regs, 4, 30) == ESP_OK) {
    reg = 10;
    if (i2c_master_transmit_receive(gauge, &reg, 1, &mode, 1, 30) == ESP_OK)
      return pocket::gauge(regs, mode);
  }
  return {0, -1};
}

void probeCard() {
  if (state.profile == Profile::unknown) {
    puts("SD skipped: confirm board profile first");
    return;
  }
  output(rail, state.profile == Profile::legacy);
  delay(15);
  spi_bus_config_t cfg{};
  cfg.mosi_io_num = 38;
  cfg.miso_io_num = 40;
  cfg.sclk_io_num = 39;
  cfg.quadwp_io_num = -1;
  cfg.quadhd_io_num = -1;
  esp_err_t rc = spi_bus_initialize(SPI3_HOST, &cfg, SPI_DMA_CH_AUTO);
  if (rc == ESP_OK) {
    sdmmc_host_t host = SDSPI_HOST_DEFAULT();
    host.max_freq_khz = 20000;
    sdspi_device_config_t dev = SDSPI_DEVICE_CONFIG_DEFAULT();
    dev.host_id = SPI3_HOST;
    dev.gpio_cs = GPIO_NUM_47;
    sdspi_dev_handle_t handle;
    rc = sdspi_host_init_device(&dev, &handle);
    if (rc == ESP_OK) {
      host.slot = handle;
      sdmmc_card_t card{};
      rc = sdmmc_card_init(&host, &card);
      if (rc == ESP_OK) {
        // Exercise the wire without mounting a filesystem or writing a block.
        alignas(4) uint8_t sector[512];
        rc = sdmmc_read_sectors(&card, sector, 0, 1);
        printf("sd_sectors=%lu ", (unsigned long)card.csd.capacity);
      }
      sdspi_host_remove_device(handle);
    }
    spi_bus_free(SPI3_HOST);
  }
  printf("sd_read=%s\n", esp_err_to_name(rc));
  memory("sd");
}

void status(const char* label) {
  auto b = battery();
  if (state.bench.id && state.bench.id == state.trial.id) {
    for (int i = 0; i < 4; ++i)
      printf("bench=%d sleep_ms=%d result=%d elapsed_ms=%d\n", i+1,
             state.bench.slept[i], state.bench.result[i], state.bench.elapsed[i]);
  }
  printf("profile=%s gauge_mv=%d gauge_pct=%d charge_pin=%d rtc_seen=%d touch_seen=%d light_seen=%d\n",
         state.profile == Profile::switched ? "switched" : state.profile == Profile::legacy ? "legacy" : "unknown",
         b.mv, b.percent, gpio_get_level(GPIO_NUM_11), present(0x51), present(0x40), present(0x36));
  printf("last_timer_ms=%d ", state.lastTimerMs);
  printf("trial=%08lx pending=%d attempts=%d timer_wakes=%d last_ms=%d min_internal=%d\n",
         (unsigned long)state.trial.id, state.trial.pending, state.trial.attempts, state.timerWakes,
         state.lastAttemptMs, state.minimumInternal);
  if (state.profile != Profile::unknown && heap_caps_get_total_size(MALLOC_CAP_SPIRAM)) {
    showPanel(label, b, state.trial);
    displayed = true;
  } else {
    puts("Panel skipped: check PSRAM and confirm profile over USB");
  }
  memory("status");
}

int64_t clockMs() {
  timeval tv{};
  gettimeofday(&tv, nullptr);
  return int64_t(tv.tv_sec) * 1000 + tv.tv_usec / 1000;
}

void sleepFor(Wake action, int seconds) {
  // Don't enter an immediate wake loop when Power is still held down.
  for (int i = 0; i < 100 && gpio_get_level(power); ++i) delay(20);
  if (gpio_get_level(power)) {
    puts("Release Power before sleep");
    return;
  }
  state.wake = action;
  printf("sleep_s=%d pending=%d\n", seconds, state.trial.pending);
  fflush(stdout);
  sleepPanel();
  if (gauge) i2c_master_bus_rm_device(gauge);
  if (bus) i2c_del_master_bus(bus);
  for (auto pin : {GPIO_NUM_1, GPIO_NUM_2}) input(pin, GPIO_FLOATING);
  hold(latch, 1);
  // This build never boots the digitizer firmware. Leave it in reset.
  hold(touchReset, 0);
  if (state.profile != Profile::unknown) {
    int off = state.profile == Profile::switched;
    hold(displayReset, off);
    hold(rail, off);
  }
  ESP_ERROR_CHECK(rtc_gpio_init(power));
  ESP_ERROR_CHECK(rtc_gpio_set_direction(power, RTC_GPIO_MODE_INPUT_ONLY));
  ESP_ERROR_CHECK(rtc_gpio_pullup_dis(power));
  ESP_ERROR_CHECK(rtc_gpio_pulldown_en(power));
  ESP_ERROR_CHECK(esp_sleep_pd_config(ESP_PD_DOMAIN_RTC_PERIPH, ESP_PD_OPTION_ON));
  ESP_ERROR_CHECK(esp_sleep_enable_ext1_wakeup_io(1ULL << power, ESP_EXT1_WAKEUP_ANY_HIGH));
  if (seconds > 0) ESP_ERROR_CHECK(esp_sleep_enable_timer_wakeup(uint64_t(seconds) * 1000000));
  esp_sleep_config_gpio_isolate();
  gpio_deep_sleep_hold_en();
  state.sleptAt = clockMs();
  esp_deep_sleep_start();
}

void attempt() {
  auto& trial = state.trial;
  auto b = battery();
  if (!trial.allowed(b) || !state.network.ready()) {
    trial.pause();
    puts("No upload: check queue, network settings and battery");
    return;
  }
  auto start = esp_timer_get_time();
  trial.sent(upload(state.network, trial.id));
  state.lastAttemptMs = (esp_timer_get_time() - start) / 1000;
  printf("trial=%08lx attempt=%d ack=%d ms=%d\n", (unsigned long)trial.id,
         trial.attempts, !trial.pending, state.lastAttemptMs);
}

void sleepAfterAttempt() {
  int wait = state.trial.dueIn();
  sleepFor(wait ? Wake::upload : Wake::manual, wait);
}

// Return to USB after the final attempt or any unexpected result. Unlike a
// normal unattended sync this does not require a Power press for recovery.
void benchAttempt() {
  auto& trial = state.trial;
  auto& bench = state.bench;
  auto step = bench.step(trial);
  if (step != pocket::Step::stop && trial.allowed(battery())) {
    auto start = esp_timer_get_time();
    int result = step == pocket::Step::offline ? offlineAttempt() :
                 localAttempt(bench.id, step == pocket::Step::busy ? 503 : 204);
    state.lastAttemptMs = (esp_timer_get_time() - start) / 1000;
    bench.elapsed[trial.attempts] = state.lastAttemptMs;
    if (bench.record(trial, trial.attempts ? state.lastTimerMs : 0, result)) {
      trial.sent(result == 204);
      if (trial.dueIn()) sleepFor(Wake::bench, trial.dueIn());
    }
  }
  trial.pause();
  bench.active = false;
}

void command(const char* cmd) {
  auto& net = state.network;
  char host[16], end;
  int port, seconds;
  if (!strcmp(cmd, "status")) status("READY");
  else if (!strcmp(cmd, "sd")) probeCard();
  else if (!strcmp(cmd, "bench") && state.profile == Profile::switched &&
           !net.ready() && state.bench.start(state.trial, esp_random() | 1u)) {
    benchAttempt();
    puts("Bench stopped");
  }
  else if (!strcmp(cmd, "clear")) {
    state.bench = {};
    state.trial = {};
    net = {};
    puts("Trial and network settings cleared");
  } else if (!strcmp(cmd, "sleep")) sleepFor(Wake::manual, 0);
  else if (!strcmp(cmd, "timer")) sleepFor(Wake::once, 15);
  else if (!strcmp(cmd, "retry") && state.trial.pending) {
    attempt();
    sleepAfterAttempt();
  } else if (state.profile == Profile::unknown &&
             (!strcmp(cmd, "legacy") || !strcmp(cmd, "switched"))) {
    state.profile = !strcmp(cmd, "legacy") ? Profile::legacy : Profile::switched;
    if (state.profile == Profile::legacy) output(rail, 1);
    status("READY");
  } else if (sscanf(cmd, "target %15s %5d%c", host, &port, &end) == 2 && pocket::validTarget(host, port)) {
    strcpy(net.host, host);
    net.port = port;
    puts("Receiver set");
  } else if (!strncmp(cmd, "ssid ", 5) && cmd[5] && strlen(cmd+5) <= 32) {
    strcpy(net.ssid, cmd+5);
    puts("SSID set");
  } else if (!strncmp(cmd, "key ", 4) && strlen(cmd+4) >= 8 && strlen(cmd+4) <= 63) {
    memset(net.key, 0, sizeof net.key);
    strcpy(net.key, cmd+4);
    puts("Test network key set");
  } else if (sscanf(cmd, "trial %4d%c", &seconds, &end) == 1 && net.ready() &&
             state.trial.start(esp_random(), seconds)) {
    attempt();
    sleepAfterAttempt();
  } else puts("Check parameters. Commands: status bench sd sleep timer target ssid key trial retry clear");
}

// USB Serial/JTAG console, one command per line. Never echo the buffer.
void console() {
  static char line[96];
  static size_t used;
  char chunk[48];
  // The nonblocking VFS read checks a driver ring buffer that this
  // polling console never installs. Read the USB FIFO directly.
  int count = usb_serial_jtag_ll_read_rxfifo(reinterpret_cast<uint8_t*>(chunk), sizeof chunk);
  for (int i = 0; i < count; ++i) {
    if (chunk[i] == '\n' || chunk[i] == '\r') {
      if (used && used < sizeof line) {
        line[used] = 0;
        command(line);
      }
      memset(line, 0, sizeof line);
      used = 0;
    } else if (used < sizeof line) line[used++] = chunk[i];
  }
}
}  // namespace

void memory(const char* stage) {
  constexpr uint32_t caps = MALLOC_CAP_INTERNAL | MALLOC_CAP_8BIT;
  int minimum = heap_caps_get_minimum_free_size(caps);
  if (!state.minimumInternal || minimum < state.minimumInternal) state.minimumInternal = minimum;
  printf("stage=%s internal=%u largest=%u min=%d psram=%u stack_margin=%u\n", stage,
         unsigned(heap_caps_get_free_size(caps)), unsigned(heap_caps_get_largest_free_block(caps)),
         minimum, unsigned(heap_caps_get_free_size(MALLOC_CAP_SPIRAM)),
         unsigned(uxTaskGetStackHighWaterMark(nullptr)));
}

extern "C" void app_main() {
  output(latch, 1);
  gpio_deep_sleep_hold_dis();
  rtc_gpio_deinit(power);
  input(power, GPIO_PULLDOWN_ONLY);
  input(up, GPIO_PULLUP_ONLY);
  input(down, GPIO_PULLUP_ONLY);
  input(GPIO_NUM_11, GPIO_FLOATING);
  // The SDK's default display init drives GPIO6 high, cutting power to
  // switched SD cards. Own the shared pin explicitly, outside display init.
  BoardConfig::ACTIVE.display.powerEnable = BoardConfig::PIN_UNASSIGNED;
  auto cause = esp_sleep_get_wakeup_cause();
  if (cause == ESP_SLEEP_WAKEUP_TIMER)
    state.lastTimerMs = std::min<int64_t>(INT32_MAX, clockMs() - state.sleptAt);
  auto purpose = state.wake;
  state.wake = Wake::manual;
  printf("Shisho A4 diagnostic reset=%d wake=%d\n", int(esp_reset_reason()), int(cause));
  memory("boot");
  initBus();
  if (cause == ESP_SLEEP_WAKEUP_TIMER) {
    ++state.timerWakes;
    if (purpose == Wake::bench) benchAttempt();
    else if (purpose == Wake::upload) {
      if (state.trial.pending) attempt();
      sleepAfterAttempt();
    } else if (purpose == Wake::once) sleepFor(Wake::manual, 0);
  }
  if (state.profile == Profile::legacy) output(rail, 1);
  if (cause == ESP_SLEEP_WAKEUP_EXT1 && state.trial.pending && purpose != Wake::bench) attempt();
  if (purpose != Wake::bench) status(cause == ESP_SLEEP_WAKEUP_EXT1 ? "POWER WAKE" : "READY");
  int last = 0;
  while (true) {
    console();
    idlePanel();
    int pressed = !gpio_get_level(up) ? 1 : !gpio_get_level(down) ? 2 : gpio_get_level(power) ? 3 : 0;
    if (pressed && !last) {
      printf("button=%d\n", pressed);
      if (pressed == 1) sleepFor(Wake::once, 15);
      if (pressed == 2) sleepFor(Wake::manual, 0);
      if (pressed == 3 && displayed) status("POWER");
    }
    last = pressed;
    delay(30);
  }
}
