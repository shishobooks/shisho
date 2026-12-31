// Replay the same page visits against CrossPoint and a proposed native timer.
#include "ReaderSession.h"
#include <algorithm>
#include <cassert>
#include <iostream>

int main() {
  ReaderSession stock;
  int now = 0, counted = 0, position = 4000;
  auto render = [&]() { stock.onRenderComplete(now * 1000, 1767618000 + now, true, position); };
  auto leave = [&](int seconds, int direction) {
    now += seconds;
    if (seconds >= 3) counted += std::min(seconds, 90);
    if (direction != 0) {
      stock.noteTurn(direction > 0, true);
      position += direction * 100;
      render();
    }
  };
  render();
  leave(37, 0);  // Sleep on the first page.
  assert(!stock.isEmitWorthy() && counted == 37);
  std::cout << "One page before sleep: CrossPoint " << stock.durationSeconds()
            << "s, prototype " << counted << "s\n";
  stock.reset();
  counted = 0;
  render();
  leave(2, 1);
  leave(130, 1);
  leave(19, -1);
  leave(37, 0);
  std::cout << "Two forward turns, one back, sleep: CrossPoint " << stock.durationSeconds()
            << "s, prototype " << counted << "s\n";
  assert(stock.durationSeconds() == 132 && counted == 146);
}
