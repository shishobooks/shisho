# Shisho pocket reader

The reader lives in the main Shisho repository. The first shared code is the [portable reader core](reader/reading.h) for navigation, visit timing and remote buttons. The [desktop reader](../tools/pocketprototype/desktop/reader.cpp) and [A4 card build](../tools/pocketprototype/firmware/card/card.cpp) consume the same header. Hardware input belongs behind that boundary.

The frontlit A4 adapter [decodes complete controller reports](firmware/a4/touch.h) and [tracks taps and Home](firmware/a4/press.h). Sensor coordinates still need calibration on glass. The default motion tolerance is provisional. A cancelled or ambiguous gesture must clear before another tap can begin. The [independent controller program](https://github.com/chromanaut/gslx680-lab/releases/tag/v0.2.1) is built separately under its [MIT license](firmware/a4/LICENSE.gslx680).

Run `mise test:pocket:a4` for the input, timing and recovery checks and `mise test:pocket` for headless reading. Neither needs an A4. Keep diagnostic boot commands, synthetic clocks, injected credentials and fault injection in [the lab](../tools/pocketprototype/firmware/native/README.md). No user-installable firmware is available yet.
