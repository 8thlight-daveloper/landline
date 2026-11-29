#import <AppKit/AppKit.h>
#include "opener_darwin.h"

int LandlineOpenInConsole(const char *path) {
  NSString *pathText = [NSString stringWithUTF8String:path];
  if (pathText == nil) {
    return 0;
  }
  NSURL *file = [NSURL fileURLWithPath:pathText];
  NSURL *console = [[NSWorkspace sharedWorkspace] URLForApplicationWithBundleIdentifier:@"com.apple.Console"];
  if (console == nil) {
    return 0;
  }
  __block BOOL opened = NO;
  dispatch_semaphore_t done = dispatch_semaphore_create(0);
  [[NSWorkspace sharedWorkspace] openURLs:@[file]
                     withApplicationAtURL:console
                            configuration:[NSWorkspaceOpenConfiguration configuration]
                        completionHandler:^(NSRunningApplication *app, NSError *error) {
    opened = error == nil;
    dispatch_semaphore_signal(done);
  }];
  dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 10 * NSEC_PER_SEC));
  return opened ? 1 : 0;
}
