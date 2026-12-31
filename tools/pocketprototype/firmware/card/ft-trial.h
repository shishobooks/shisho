#pragma once
#include <freetype/config/ftoption.h>
// Static Latin fonts only. Leave room in internal RAM for the SD driver.
#undef TT_CONFIG_OPTION_GX_VAR_SUPPORT
#undef AF_CONFIG_OPTION_CJK
#undef AF_CONFIG_OPTION_INDIC
