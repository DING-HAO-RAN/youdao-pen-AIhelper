/*
 * fs_plugin.c — readex 原生 fs 模块（有道词典笔 jsapi 插件）
 *
 * 按框架 jsapi ABI 导出 custom_init_jsapis，把本模块注册为 ES 模块 "fs"，
 * 让 `import fs from 'fs'` 在未内置 fs jsapi 的固件（如 PenOS 4.3.5+）上也能解析。
 *
 * 基于 adogecheems/doge-comic jsapi/src/fs.cpp（AGPLv3）移植补全：
 *   - readdir 支持 withFileTypes（Dirent: name/path/isFile()/isDirectory()）
 *   - 新增 exists / mkdir（递归）/ rm（递归）
 *   - 错误以 Error 对象 reject（message: "<syscall> <path>: <strerror>"）
 *
 * API 面（与 readex 调用面逐一对应，勿随意更改形状）：
 *   readdir(path[, {withFileTypes}]) -> Promise<[{name,path,isFile(),isDirectory()}]|string[]>
 *   stat(path)      -> Promise<{size,mode,mtimeMs,isFile,isDirectory}>  // 此处为布尔属性
 *   exists(path)    -> Promise<boolean>
 *   mkdir(path)     -> Promise<boolean>   // mkdir -p 语义，成功 true / 失败 false
 *   rm(path)        -> Promise<boolean>   // rm -rf 语义（文件或非空目录）
 *   unlink(path)    -> Promise<boolean>   // 仅删文件
 *   readFile(path)  -> Promise<string>
 *   writeFile(path, data) -> Promise<undefined>  // 失败 reject
 *
 * P5 编译（见 tools/build_fs_plugin.ps1）：
 *   zig cc -target aarch64-linux-gnu.2.29 -shared -fPIC -O2 \
 *       -I native/quickjs native/fs_plugin.c -o libs/libjsapi_fs.so
 *
 * SPDX-License-Identifier: AGPL-3.0
 * 上游出处：https://github.com/adogecheems/doge-comic （jsapi/src/fs.cpp，作者 adogecheems）
 */

#include "quickjs.h"

#include <dirent.h>
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <sys/stat.h>
#include <sys/time.h>
#include <sys/types.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <netinet/in.h>
#include <arpa/inet.h>
#include <signal.h>
#include <unistd.h>

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <ctype.h>

/* ---- 宿主框架接口（iot-miniapp-sdk jsmodules/JSCModuleExtension.h）----
 * registerCModuleLoader 由框架提供，.so 内保持未定义动态符号即可。 */
typedef JSModuleDef* (*LoadCModuleFunction)(JSContext* context, const char* moduleName);
extern void registerCModuleLoader(const char* moduleName, LoadCModuleFunction loader);

/* ---------------- Promise 工具（沿用上游 fs.cpp 的包装方式） ---------------- */

static JSValue make_resolved_promise(JSContext* ctx, JSValue value)
{
    JSValue funcs[2];
    JSValue promise = JS_NewPromiseCapability(ctx, funcs);
    JS_Call(ctx, funcs[0], JS_UNDEFINED, 1, (JSValueConst*)&value);
    JS_FreeValue(ctx, funcs[0]);
    JS_FreeValue(ctx, funcs[1]);
    JS_FreeValue(ctx, value);
    return promise;
}

static JSValue make_rejected_promise(JSContext* ctx, JSValue error)
{
    JSValue funcs[2];
    JSValue promise = JS_NewPromiseCapability(ctx, funcs);
    JS_Call(ctx, funcs[1], JS_UNDEFINED, 1, (JSValueConst*)&error);
    JS_FreeValue(ctx, funcs[0]);
    JS_FreeValue(ctx, funcs[1]);
    JS_FreeValue(ctx, error);
    return promise;
}

static JSValue make_error(JSContext* ctx, const char* syscall, const char* path)
{
    char msg[512];
    snprintf(msg, sizeof(msg), "%s %s: %s",
             syscall, path ? path : "", strerror(errno));
    JSValue error = JS_NewError(ctx);
    JS_SetPropertyStr(ctx, error, "message", JS_NewString(ctx, msg));
    return error;
}

static JSValue make_text_error(JSContext* ctx, const char* message)
{
    JSValue error = JS_NewError(ctx);
    JS_SetPropertyStr(ctx, error, "message", JS_NewString(ctx, message));
    return error;
}

static JSValue reject_errno(JSContext* ctx, const char* syscall, const char* path)
{
    return make_rejected_promise(ctx, make_error(ctx, syscall, path));
}

static JSValue resolve_bool(JSContext* ctx, int value)
{
    return make_resolved_promise(ctx, JS_NewBool(ctx, value != 0));
}

/* ---------------- 路径工具 ---------------- */

/* 拼接 dir + "/" + name，调用方 free */
static char* path_join(const char* dir, const char* name)
{
    size_t dl = strlen(dir);
    size_t nl = strlen(name);
    int need_sep = (dl > 0 && dir[dl - 1] != '/');
    char* buf = (char*)malloc(dl + need_sep + nl + 1);
    if (!buf)
        return NULL;
    memcpy(buf, dir, dl);
    if (need_sep)
        buf[dl] = '/';
    memcpy(buf + dl + need_sep, name, nl + 1);
    return buf;
}

/* mkdir -p：逐级创建，已存在且为目录视为成功 */
static int mkdir_p(const char* path)
{
    size_t len = strlen(path);
    char* buf = (char*)malloc(len + 1);
    if (!buf)
        return -1;
    memcpy(buf, path, len + 1);

    char* p = buf;
    if (*p == '/')
        p++;
    for (; *p; p++) {
        if (*p != '/')
            continue;
        *p = '\0';
        if (mkdir(buf, 0755) != 0 && errno != EEXIST) {
            free(buf);
            return -1;
        }
        *p = '/';
    }
    if (mkdir(buf, 0755) != 0 && errno != EEXIST) {
        free(buf);
        return -1;
    }
    free(buf);
    return 0;
}

/* rm -rf：递归删除文件或目录（不跟随符号链接），成功 0 / 失败 -1 */
static int rm_rf(const char* path)
{
    struct stat st;
    if (lstat(path, &st) != 0)
        return -1;

    if (!S_ISDIR(st.st_mode))
        return unlink(path);

    DIR* dir = opendir(path);
    if (!dir)
        return -1;

    struct dirent* ent;
    int ret = 0;
    while ((ent = readdir(dir))) {
        if (!strcmp(ent->d_name, ".") || !strcmp(ent->d_name, ".."))
            continue;
        char* child = path_join(path, ent->d_name);
        if (!child) {
            ret = -1;
            break;
        }
        ret = rm_rf(child);
        free(child);
        if (ret != 0)
            break;
    }
    closedir(dir);
    if (ret != 0)
        return -1;
    return rmdir(path);
}

/* ---------------- Dirent 方法（从隐藏属性读取类型） ---------------- */

static JSValue dirent_is_file(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)argc;
    (void)argv;
    JSValue flag = JS_GetPropertyStr(ctx, this_val, "__isFile");
    JSValue ret = JS_NewBool(ctx, JS_ToBool(ctx, flag));
    JS_FreeValue(ctx, flag);
    return ret;
}

static JSValue dirent_is_directory(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)argc;
    (void)argv;
    JSValue flag = JS_GetPropertyStr(ctx, this_val, "__isDirectory");
    JSValue ret = JS_NewBool(ctx, JS_ToBool(ctx, flag));
    JS_FreeValue(ctx, flag);
    return ret;
}

/* ---------------- fs 方法 ---------------- */

static JSValue fs_readdir(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    const char* path = JS_ToCString(ctx, argv[0]);
    if (!path)
        return JS_EXCEPTION;

    int with_types = 0;
    if (argc > 1 && JS_IsObject(argv[1])) {
        JSValue flag = JS_GetPropertyStr(ctx, argv[1], "withFileTypes");
        with_types = JS_ToBool(ctx, flag);
        JS_FreeValue(ctx, flag);
    }

    DIR* dir = opendir(path);
    if (!dir) {
        JSValue err = make_error(ctx, "readdir", path);
        JS_FreeCString(ctx, path);
        return make_rejected_promise(ctx, err);
    }

    JSValue arr = JS_NewArray(ctx);
    struct dirent* ent;
    uint32_t idx = 0;

    while ((ent = readdir(dir))) {
        if (!strcmp(ent->d_name, ".") || !strcmp(ent->d_name, ".."))
            continue;

        if (!with_types) {
            JS_SetPropertyUint32(ctx, arr, idx++, JS_NewString(ctx, ent->d_name));
            continue;
        }

        char* full = path_join(path, ent->d_name);
        struct stat st;
        int is_file = 0, is_dir = 0;
        if (full && lstat(full, &st) == 0) {
            is_file = S_ISREG(st.st_mode);
            is_dir = S_ISDIR(st.st_mode);
        }

        JSValue obj = JS_NewObject(ctx);
        JS_SetPropertyStr(ctx, obj, "name", JS_NewString(ctx, ent->d_name));
        JS_SetPropertyStr(ctx, obj, "path",
                          JS_NewString(ctx, full ? full : ent->d_name));
        JS_SetPropertyStr(ctx, obj, "__isFile", JS_NewBool(ctx, is_file));
        JS_SetPropertyStr(ctx, obj, "__isDirectory", JS_NewBool(ctx, is_dir));
        JS_SetPropertyStr(ctx, obj, "isFile",
                          JS_NewCFunction(ctx, dirent_is_file, "isFile", 0));
        JS_SetPropertyStr(ctx, obj, "isDirectory",
                          JS_NewCFunction(ctx, dirent_is_directory, "isDirectory", 0));
        JS_SetPropertyUint32(ctx, arr, idx++, obj);
        free(full);
    }

    closedir(dir);
    JS_FreeCString(ctx, path);
    return make_resolved_promise(ctx, arr);
}

static JSValue fs_stat(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    (void)argc;
    const char* path = JS_ToCString(ctx, argv[0]);
    if (!path)
        return JS_EXCEPTION;

    struct stat st;
    if (stat(path, &st) != 0) {
        JSValue err = make_error(ctx, "stat", path);
        JS_FreeCString(ctx, path);
        return make_rejected_promise(ctx, err);
    }
    JS_FreeCString(ctx, path);

    JSValue obj = JS_NewObject(ctx);
    JS_SetPropertyStr(ctx, obj, "size", JS_NewInt64(ctx, st.st_size));
    JS_SetPropertyStr(ctx, obj, "mode", JS_NewInt32(ctx, st.st_mode));
    JS_SetPropertyStr(ctx, obj, "mtimeMs",
                      JS_NewFloat64(ctx, (double)st.st_mtime * 1000.0));
    JS_SetPropertyStr(ctx, obj, "isFile", JS_NewBool(ctx, S_ISREG(st.st_mode)));
    JS_SetPropertyStr(ctx, obj, "isDirectory", JS_NewBool(ctx, S_ISDIR(st.st_mode)));
    return make_resolved_promise(ctx, obj);
}

static JSValue fs_exists(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    (void)argc;
    const char* path = JS_ToCString(ctx, argv[0]);
    if (!path)
        return JS_EXCEPTION;
    int ok = access(path, F_OK) == 0;
    JS_FreeCString(ctx, path);
    return resolve_bool(ctx, ok);
}

static JSValue fs_mkdir(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    (void)argc;
    const char* path = JS_ToCString(ctx, argv[0]);
    if (!path)
        return JS_EXCEPTION;
    int ok = mkdir_p(path) == 0;
    JS_FreeCString(ctx, path);
    return resolve_bool(ctx, ok);
}

static JSValue fs_rm(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    (void)argc;
    const char* path = JS_ToCString(ctx, argv[0]);
    if (!path)
        return JS_EXCEPTION;
    int ok = rm_rf(path) == 0;
    JS_FreeCString(ctx, path);
    return resolve_bool(ctx, ok);
}

static JSValue fs_unlink(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    (void)argc;
    const char* path = JS_ToCString(ctx, argv[0]);
    if (!path)
        return JS_EXCEPTION;
    int ok = unlink(path) == 0;
    JS_FreeCString(ctx, path);
    return resolve_bool(ctx, ok);
}

/* P5 ships GNU libiconv (not glibc gconv) for GBK and UTF-16. Load its
 * libiconv-prefixed ABI lazily so the plugin still loads on other runtimes. */
typedef void* (*GnuIconvOpen)(const char*, const char*);
typedef size_t (*GnuIconv)(void*, char**, size_t*, char**, size_t*);
typedef int (*GnuIconvClose)(void*);

static GnuIconvOpen g_iconv_open;
static GnuIconv g_iconv;
static GnuIconvClose g_iconv_close;
static int g_iconv_ready;

static int load_gnu_iconv(void)
{
    if (g_iconv_ready)
        return 1;
    void* handle = dlopen("libiconv.so.2", RTLD_LAZY | RTLD_LOCAL);
    if (!handle)
        return 0;
    g_iconv_open = (GnuIconvOpen)dlsym(handle, "libiconv_open");
    g_iconv = (GnuIconv)dlsym(handle, "libiconv");
    g_iconv_close = (GnuIconvClose)dlsym(handle, "libiconv_close");
    if (!g_iconv_open || !g_iconv || !g_iconv_close)
        return 0;
    g_iconv_ready = 1;
    return 1;
}

static int utf8_valid(const unsigned char* p, size_t n)
{
    size_t i = 0;
    while (i < n) {
        unsigned char c = p[i];
        if (c < 0x80) {
            i++;
            continue;
        }
        int tail;
        unsigned char lo = 0x80, hi = 0xBF;
        if (c >= 0xC2 && c <= 0xDF) {
            tail = 1;
        } else if (c >= 0xE0 && c <= 0xEF) {
            tail = 2;
            if (c == 0xE0) lo = 0xA0;
            if (c == 0xED) hi = 0x9F;
        } else if (c >= 0xF0 && c <= 0xF4) {
            tail = 3;
            if (c == 0xF0) lo = 0x90;
            if (c == 0xF4) hi = 0x8F;
        } else {
            return 0;
        }
        if (i + (size_t)tail >= n)
            return 0;
        if (p[i + 1] < lo || p[i + 1] > hi)
            return 0;
        for (int j = 2; j <= tail; j++) {
            if ((p[i + j] & 0xC0) != 0x80)
                return 0;
        }
        i += (size_t)tail + 1;
    }
    return 1;
}

static int transcode_to_utf8(const unsigned char* input, size_t input_len,
                             const char* from, char** output, size_t* output_len)
{
    errno = 0;
    if (!load_gnu_iconv()) {
        errno = ENOSYS;
        return -1;
    }
    void* cd = g_iconv_open("UTF-8", from);
    if (cd == (void*)-1)
        return -1;

    /* Worst case: every invalid single byte becomes a 3-byte U+FFFD. */
    size_t capacity = input_len * 3 + 16;
    char* buffer = (char*)malloc(capacity);
    if (!buffer) {
        g_iconv_close(cd);
        errno = ENOMEM;
        return -1;
    }
    char* in = (char*)input;
    size_t in_left = input_len;
    char* out = buffer;
    size_t out_left = capacity;
    size_t rc = g_iconv(cd, &in, &in_left, &out, &out_left);
    int saved_errno = errno;
    g_iconv_close(cd);
    if (rc == (size_t)-1 || in_left != 0) {
        free(buffer);
        errno = saved_errno ? saved_errno : EILSEQ;
        return -1;
    }
    *output = buffer;
    *output_len = capacity - out_left;
    return 0;
}

static JSValue fs_read_file(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    (void)argc;
    const char* path = JS_ToCString(ctx, argv[0]);
    if (!path)
        return JS_EXCEPTION;

    FILE* fp = fopen(path, "rb");
    if (!fp) {
        JSValue err = make_error(ctx, "readFile", path);
        JS_FreeCString(ctx, path);
        return make_rejected_promise(ctx, err);
    }

    fseek(fp, 0, SEEK_END);
    long size = ftell(fp);
    rewind(fp);
    if (size < 0)
        size = 0;

    char* buf = (char*)malloc((size_t)size + 1);
    if (!buf) {
        fclose(fp);
        JS_FreeCString(ctx, path);
        return make_rejected_promise(ctx, JS_NewError(ctx));
    }
    size_t nread = fread(buf, 1, (size_t)size, fp);
    fclose(fp);

    const unsigned char* u = (const unsigned char*)buf;
    const char* text = buf;
    size_t text_len = (size_t)nread;
    char* converted = NULL;
    const char* source_encoding = NULL;
    int transcoded = 0;

    if (text_len >= 3 && u[0] == 0xEF && u[1] == 0xBB && u[2] == 0xBF) {
        text += 3;
        text_len -= 3;
    } else if (text_len >= 4 && u[0] == 0xFF && u[1] == 0xFE && u[2] == 0 && u[3] == 0) {
        source_encoding = "UTF-32LE";
        text += 4;
        text_len -= 4;
        transcoded = 1;
    } else if (text_len >= 4 && u[0] == 0 && u[1] == 0 && u[2] == 0xFE && u[3] == 0xFF) {
        source_encoding = "UTF-32BE";
        text += 4;
        text_len -= 4;
        transcoded = 1;
    } else if (text_len >= 2 && u[0] == 0xFF && u[1] == 0xFE) {
        source_encoding = "UTF-16LE";
        text += 2;
        text_len -= 2;
        transcoded = 1;
    } else if (text_len >= 2 && u[0] == 0xFE && u[1] == 0xFF) {
        source_encoding = "UTF-16BE";
        text += 2;
        text_len -= 2;
        transcoded = 1;
    } else if (!utf8_valid(u, (size_t)nread)) {
        source_encoding = "GBK";
        transcoded = 1;
    }

    if (transcoded) {
        char* utf8 = NULL;
        size_t utf8_len = 0;
        if (transcode_to_utf8((const unsigned char*)text, text_len, source_encoding,
                              &utf8, &utf8_len) != 0) {
            JSValue err = make_text_error(ctx, "readFile: unsupported or invalid text encoding");
            free(buf);
            JS_FreeCString(ctx, path);
            return make_rejected_promise(ctx, err);
        }
        converted = utf8;
        text = utf8;
        text_len = utf8_len;
    }

    JSValue result = JS_NewStringLen(ctx, text, text_len);
    free(converted);
    free(buf);
    JS_FreeCString(ctx, path);
    return make_resolved_promise(ctx, result);
}

static JSValue fs_write_file(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    (void)argc;
    const char* path = JS_ToCString(ctx, argv[0]);
    if (!path)
        return JS_EXCEPTION;

    size_t len;
    const char* data = JS_ToCStringLen(ctx, &len, argv[1]);
    if (!data) {
        JS_FreeCString(ctx, path);
        return JS_EXCEPTION;
    }

    FILE* fp = fopen(path, "wb");
    if (!fp) {
        JSValue err = make_error(ctx, "writeFile", path);
        JS_FreeCString(ctx, path);
        JS_FreeCString(ctx, data);
        return make_rejected_promise(ctx, err);
    }
    fwrite(data, 1, len, fp);
    fclose(fp);

    JS_FreeCString(ctx, path);
    JS_FreeCString(ctx, data);
    return make_resolved_promise(ctx, JS_UNDEFINED);
}

/* 选择器专属扩展：桥接服务未监听 127.0.0.1:8787 时，以双 fork 守护方式拉起本机 qt-bridge。
 * 设备重启后打开一次「AI答疑模型」即可恢复服务；不使用 rootfs 或系统启动项。 */
static int bridge_is_alive(void)
{
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0)
        return 0;
    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons(8787);
    inet_pton(AF_INET, "127.0.0.1", &addr.sin_addr);
    int ok = connect(fd, (struct sockaddr*)&addr, sizeof(addr)) == 0;
    close(fd);
    return ok;
}

static JSValue fs_start_bridge(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    (void)argc;
    (void)argv;
    if (bridge_is_alive())
        return JS_TRUE;
    pid_t pid = fork();
    if (pid < 0)
        return JS_FALSE;
    if (pid == 0) {
        setsid();
        pid_t pid2 = fork();
        if (pid2 != 0)
            _exit(pid2 < 0 ? 1 : 0);
        int nullfd = open("/dev/null", O_RDONLY);
        if (nullfd >= 0) {
            dup2(nullfd, STDIN_FILENO);
            if (nullfd > 2) close(nullfd);
        }
        int logfd = open("/userdisk/p5lab/ai-bridge/bridge.log", O_WRONLY | O_CREAT | O_APPEND, 0644);
        if (logfd >= 0) {
            dup2(logfd, STDOUT_FILENO);
            dup2(logfd, STDERR_FILENO);
            if (logfd > 2) close(logfd);
        }
        /* 不能把宿主运行时的 IPC 套接字继承给守护进程，否则 miniapp_cli 会一直等连接关闭。 */
        for (int fd = 3; fd < 1024; fd++)
            close(fd);
        execl("/userdisk/p5lab/ai-bridge/qt-bridge", "qt-bridge", (char*)NULL);
        _exit(127);
    }
    waitpid(pid, NULL, 0);
    usleep(350000);
    return bridge_is_alive() ? JS_TRUE : JS_FALSE;
}

/* ---------------- 选择器 v2：本机桥接 HTTP 调用 ----------------
 * 设备 MiniApp 的 JS 环境没有 fetch/XHR；这里直接在 aarch64 原生插件中用
 * 阻塞 socket 访问 127.0.0.1:8787（仅限本机回环），返回 Promise<{status, body}>。
 * 若桥接未启动会先以双 fork 守护方式拉起 qt-bridge（同 startBridge），再重试连接。
 * 只支持 HTTP/1.1 的 JSON 小响应（最大 8 MiB），处理 chunked 编码；不访问外网。 */

static int api_connect_once(void)
{
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0)
        return -1;
    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons(8787);
    inet_pton(AF_INET, "127.0.0.1", &addr.sin_addr);
    if (connect(fd, (struct sockaddr*)&addr, sizeof(addr)) != 0) {
        close(fd);
        return -1;
    }
    return fd;
}

static void api_spawn_bridge(void)
{
    pid_t pid = fork();
    if (pid < 0)
        return;
    if (pid == 0) {
        setsid();
        pid_t pid2 = fork();
        if (pid2 != 0)
            _exit(pid2 < 0 ? 1 : 0);
        int nullfd = open("/dev/null", O_RDONLY);
        if (nullfd >= 0) {
            dup2(nullfd, STDIN_FILENO);
            if (nullfd > 2) close(nullfd);
        }
        int logfd = open("/userdisk/p5lab/ai-bridge/bridge.log", O_WRONLY | O_CREAT | O_APPEND, 0644);
        if (logfd >= 0) {
            dup2(logfd, STDOUT_FILENO);
            dup2(logfd, STDERR_FILENO);
            if (logfd > 2) close(logfd);
        }
        execl("/userdisk/p5lab/ai-bridge/qt-bridge", "qt-bridge", (char*)NULL);
        _exit(127);
    }
    waitpid(pid, NULL, 0);
}

static int api_connect_ready(void)
{
    int fd = api_connect_once();
    if (fd >= 0)
        return fd;
    api_spawn_bridge();
    for (int i = 0; i < 60; i++) {
        usleep(100000);
        fd = api_connect_once();
        if (fd >= 0)
            return fd;
    }
    return -1;
}

static int api_send_all(int fd, const char* data, size_t len)
{
    size_t off = 0;
    while (off < len) {
        ssize_t n = send(fd, data + off, len - off, 0);
        if (n <= 0) {
            if (n < 0 && errno == EINTR)
                continue;
            return -1;
        }
        off += (size_t)n;
    }
    return 0;
}

static JSValue make_api_error(JSContext* ctx, const char* message)
{
    return make_rejected_promise(ctx, make_text_error(ctx, message));
}

static int hexval(int c)
{
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'a' && c <= 'f') return c - 'a' + 10;
    if (c >= 'A' && c <= 'F') return c - 'A' + 10;
    return -1;
}

/* 将 chunked 正文解码到新分配的缓冲区；失败返回 NULL。 */
static unsigned char* api_decode_chunked(const unsigned char* src, size_t src_len, size_t* out_len)
{
    size_t cap = src_len + 1;
    unsigned char* out = (unsigned char*)malloc(cap);
    if (!out) return NULL;
    size_t pos = 0, w = 0;
    while (pos < src_len) {
        size_t line_end = pos;
        while (line_end + 1 < src_len && !(src[line_end] == '\r' && src[line_end + 1] == '\n'))
            line_end++;
        if (line_end + 1 >= src_len) { free(out); return NULL; }
        size_t chunk_size = 0;
        int any = 0;
        for (size_t i = pos; i < line_end; i++) {
            int c = src[i];
            if (c == ';' || c == ' ') break;
            int h = hexval(c);
            if (h < 0) break;
            any = 1;
            chunk_size = (chunk_size << 4) | (size_t)h;
            if (chunk_size > (8u << 20)) { free(out); return NULL; }
        }
        if (!any) { free(out); return NULL; }
        pos = line_end + 2;
        if (chunk_size == 0)
            break;
        if (pos + chunk_size + 2 > src_len) { free(out); return NULL; }
        memcpy(out + w, src + pos, chunk_size);
        w += chunk_size;
        pos += chunk_size + 2;
    }
    out[w] = 0;
    *out_len = w;
    return out;
}

static JSValue fs_api_request(JSContext* ctx, JSValueConst this_val, int argc, JSValueConst* argv)
{
    (void)this_val;
    if (argc < 2)
        return make_api_error(ctx, "api(method, path, [body]) 需要方法和路径");
    const char* method = JS_ToCString(ctx, argv[0]);
    const char* path = JS_ToCString(ctx, argv[1]);
    if (!method || !path) {
        if (method) JS_FreeCString(ctx, method);
        if (path) JS_FreeCString(ctx, path);
        return make_api_error(ctx, "api 参数无效");
    }
    size_t mlen = strlen(method);
    int ok = mlen >= 3 && mlen <= 8 && path[0] == '/';
    for (size_t i = 0; ok && i < mlen; i++)
        ok = (method[i] >= 'A' && method[i] <= 'Z');
    /* 防止请求头注入：路径/方法中不允许控制字符或空白，正文允许任意 UTF-8 */
    for (size_t i = 0; ok && path[i]; i++)
        ok = ((unsigned char)path[i] >= 0x20 && path[i] != 0x7f);
    if (!ok) {
        JS_FreeCString(ctx, method);
        JS_FreeCString(ctx, path);
        return make_api_error(ctx, "api 路径或方法无效");
    }
    const char* body = "";
    size_t body_len = 0;
    int free_body = 0;
    if (argc >= 3 && !JS_IsNull(argv[2]) && !JS_IsUndefined(argv[2])) {
        body = JS_ToCStringLen(ctx, &body_len, argv[2]);
        if (!body) {
            JS_FreeCString(ctx, method);
            JS_FreeCString(ctx, path);
            return make_api_error(ctx, "api 请求体无法序列化");
        }
        free_body = 1;
    }
    int fd = api_connect_ready();
    if (fd < 0) {
        if (free_body) JS_FreeCString(ctx, body);
        JS_FreeCString(ctx, method);
        JS_FreeCString(ctx, path);
        return make_api_error(ctx, "本机桥接服务未启动，请稍后重试");
    }
    struct timeval tv;
    tv.tv_sec = 30;
    tv.tv_usec = 0;
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));

    size_t hdr_cap = mlen + strlen(path) + 320;
    char* hdr = (char*)malloc(hdr_cap);
    if (!hdr) {
        close(fd);
        if (free_body) JS_FreeCString(ctx, body);
        JS_FreeCString(ctx, method);
        JS_FreeCString(ctx, path);
        return make_api_error(ctx, "内存不足");
    }
    int hlen = snprintf(hdr, hdr_cap,
        "%s %s HTTP/1.1\r\nHost: 127.0.0.1:8787\r\nConnection: close\r\nAccept: application/json\r\n"
        "Content-Type: application/json; charset=utf-8\r\nContent-Length: %zu\r\nUser-Agent: P5Assistant/2\r\n\r\n",
        method, path, body_len);
    if (hlen <= 0 || (size_t)hlen >= hdr_cap || api_send_all(fd, hdr, (size_t)hlen) != 0 ||
        (body_len > 0 && api_send_all(fd, body, body_len) != 0)) {
        free(hdr);
        close(fd);
        if (free_body) JS_FreeCString(ctx, body);
        JS_FreeCString(ctx, method);
        JS_FreeCString(ctx, path);
        return make_api_error(ctx, "请求本机桥接服务失败");
    }
    free(hdr);
    if (free_body) JS_FreeCString(ctx, body);
    JS_FreeCString(ctx, method);
    JS_FreeCString(ctx, path);

    size_t cap = 16384, len = 0;
    unsigned char* raw = (unsigned char*)malloc(cap);
    if (!raw) {
        close(fd);
        return make_api_error(ctx, "内存不足");
    }
    for (;;) {
        if (len + 4096 + 1 > cap) {
            if (cap >= (8u << 20) + 65536) {
                free(raw);
                close(fd);
                return make_api_error(ctx, "桥接响应过大");
            }
            cap *= 2;
            unsigned char* nb = (unsigned char*)realloc(raw, cap);
            if (!nb) {
                free(raw);
                close(fd);
                return make_api_error(ctx, "内存不足");
            }
            raw = nb;
        }
        ssize_t n = recv(fd, raw + len, cap - len - 1, 0);
        if (n < 0) {
            if (errno == EINTR) continue;
            free(raw);
            close(fd);
            return make_api_error(ctx, errno == EAGAIN || errno == EWOULDBLOCK ? "桥接响应超时" : "读取桥接响应失败");
        }
        if (n == 0)
            break;
        len += (size_t)n;
    }
    close(fd);
    raw[len] = 0;
    unsigned char* sep = NULL;
    for (size_t i = 0; i + 3 < len; i++) {
        if (raw[i] == '\r' && raw[i + 1] == '\n' && raw[i + 2] == '\r' && raw[i + 3] == '\n') {
            sep = raw + i;
            break;
        }
    }
    if (!sep) {
        free(raw);
        return make_api_error(ctx, "桥接响应格式异常");
    }
    int status = 0;
    if (sscanf((const char*)raw, "HTTP/%*s %d", &status) != 1) {
        free(raw);
        return make_api_error(ctx, "桥接响应状态无效");
    }
    int chunked = 0;
    for (unsigned char* p = raw; p + 18 < sep; p++) {
        if (strncasecmp((const char*)p, "Transfer-Encoding:", 18) == 0) {
            unsigned char* eol = p;
            while (eol < sep && *eol != '\r') eol++;
            for (unsigned char* q = p + 18; q + 7 <= eol; q++) {
                if (strncasecmp((const char*)q, "chunked", 7) == 0) { chunked = 1; break; }
            }
            break;
        }
    }
    unsigned char* body_ptr = sep + 4;
    size_t body_size = len - (size_t)(body_ptr - raw);
    unsigned char* decoded = NULL;
    if (chunked) {
        decoded = api_decode_chunked(body_ptr, body_size, &body_size);
        if (!decoded) {
            free(raw);
            return make_api_error(ctx, "桥接分块响应解析失败");
        }
        body_ptr = decoded;
    }
    JSValue obj = JS_NewObject(ctx);
    JS_SetPropertyStr(ctx, obj, "status", JS_NewInt32(ctx, status));
    JS_SetPropertyStr(ctx, obj, "body", JS_NewStringLen(ctx, (const char*)body_ptr, body_size));
    free(raw);
    if (decoded) free(decoded);
    return make_resolved_promise(ctx, obj);
}

/* ---------------- 模块定义与注册 ---------------- */

static int fs_module_init(JSContext* ctx, JSModuleDef* m)
{
    JSValue fs = JS_NewObject(ctx);

    JS_SetPropertyStr(ctx, fs, "readdir", JS_NewCFunction(ctx, fs_readdir, "readdir", 1));
    JS_SetPropertyStr(ctx, fs, "stat", JS_NewCFunction(ctx, fs_stat, "stat", 1));
    JS_SetPropertyStr(ctx, fs, "exists", JS_NewCFunction(ctx, fs_exists, "exists", 1));
    JS_SetPropertyStr(ctx, fs, "mkdir", JS_NewCFunction(ctx, fs_mkdir, "mkdir", 1));
    JS_SetPropertyStr(ctx, fs, "rm", JS_NewCFunction(ctx, fs_rm, "rm", 1));
    JS_SetPropertyStr(ctx, fs, "unlink", JS_NewCFunction(ctx, fs_unlink, "unlink", 1));
    JS_SetPropertyStr(ctx, fs, "readFile", JS_NewCFunction(ctx, fs_read_file, "readFile", 1));
    JS_SetPropertyStr(ctx, fs, "writeFile", JS_NewCFunction(ctx, fs_write_file, "writeFile", 2));
    JS_SetPropertyStr(ctx, fs, "startBridge", JS_NewCFunction(ctx, fs_start_bridge, "startBridge", 0));
    JS_SetPropertyStr(ctx, fs, "api", JS_NewCFunction(ctx, fs_api_request, "api", 3));

    JS_SetModuleExport(ctx, m, "default", fs);
    return 0;
}

static JSModuleDef* fs_module_load(JSContext* ctx, const char* module_name)
{
    JSModuleDef* m = JS_NewCModule(ctx, module_name, fs_module_init);
    if (!m)
        return NULL;
    JS_AddModuleExport(ctx, m, "default");
    return m;
}

/* 框架加载 libs/libjsapi_*.so 时调用的唯一入口 */
__attribute__((visibility("default")))
void custom_init_jsapis(void)
{
    registerCModuleLoader("fs", fs_module_load);
}
