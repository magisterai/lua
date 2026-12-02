#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include "lua.h"
#include "lauxlib.h"
#include "lualib.h"

/* Native embedding adapter: all compilation, setup, and warmup precede timing. */
static int increment(lua_State *state) {
    lua_pushinteger(state, luaL_checkinteger(state, 1) + 1);
    return 1;
}

static int reenter(lua_State *state) {
    luaL_checktype(state, 1, LUA_TFUNCTION);
    lua_settop(state, 2);
    lua_call(state, 1, 1);
    return 1;
}

static double clock_seconds(void) {
    struct timespec sample;
    clock_gettime(CLOCK_MONOTONIC, &sample);
    return (double)sample.tv_sec + (double)sample.tv_nsec / 1000000000.0;
}

static int invoke(lua_State *state, int arguments, lua_Integer expected) {
    lua_pushvalue(state, 1);
    for (int index = 0; index < arguments; index++) lua_pushvalue(state, index + 2);
    if (lua_pcall(state, arguments, 1, 0) != LUA_OK) {
        fprintf(stderr, "%s\n", lua_tostring(state, -1));
        return 0;
    }
    int valid = lua_isinteger(state, -1) && lua_tointeger(state, -1) == expected;
    lua_pop(state, 1);
    return valid;
}

int main(int argument_count, char **arguments) {
    if (argument_count == 2 && strcmp(arguments[1], "--describe") == 0) {
#if defined(LUA_USE_MACOSX)
        const char *platform = "macos";
#elif defined(LUA_USE_POSIX)
        const char *platform = "posix";
#else
        const char *platform = "generic";
#endif
#if defined(LUA_USE_POSIX)
        const char *protection = "_setjmp/_longjmp";
#else
        const char *protection = "setjmp/longjmp";
#endif
        printf("%s; compiler=%s; platform=%s; protection=%s\n",
            LUA_RELEASE, __VERSION__, platform, protection);
        return 0;
    }
    if (argument_count != 5) return 1;
    lua_State *state = luaL_newstate();
    if (state == NULL) return 1;
    luaL_openlibs(state);
    lua_pushcfunction(state, increment);
    lua_setglobal(state, "increment");
    lua_pushcfunction(state, reenter);
    lua_setglobal(state, "invoke");
    if (luaL_dofile(state, arguments[1]) != LUA_OK) {
        fprintf(stderr, "%s\n", lua_tostring(state, -1));
        lua_close(state);
        return 1;
    }
    int count = lua_gettop(state) - 1;
    lua_Integer expected = (lua_Integer)strtoll(arguments[2], NULL, 10);
    int repetitions = atoi(arguments[3]);
    int warmup = atoi(arguments[4]);
    for (int index = 0; index < warmup; index++) {
        if (!invoke(state, count, expected)) return 1;
    }
    double started = clock_seconds();
    for (int index = 0; index < repetitions; index++) {
        if (!invoke(state, count, expected)) return 1;
    }
    double elapsed = clock_seconds() - started;
    printf("%.4f\n", elapsed * 1000000000.0 / repetitions);
    lua_close(state);
    return 0;
}
