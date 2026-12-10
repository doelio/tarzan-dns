#include <dispatch/dispatch.h>

extern void tarzanTrayStart(void);

static void run(void *unused) { tarzanTrayStart(); }

void tarzanRunOnMain(void) {
  dispatch_async_f(dispatch_get_main_queue(), NULL, run);
}
