# SQLite's UINT collation (ext/misc/uint.c, public domain), which the app's
# bundled SQLite loads as an extension (core's UintCollation), so titles sort
# their numbers by value as the server's do. sqlite3.h and sqlite3ext.h are
# SQLite's, for the extension API; core's tests build uint.c for the host.
cmake_minimum_required(VERSION 3.22.1)
project(sqliteuint C)

add_library(sqliteuint SHARED uint.c)
target_include_directories(sqliteuint PRIVATE ${CMAKE_CURRENT_SOURCE_DIR})
