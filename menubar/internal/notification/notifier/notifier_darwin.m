#import <UserNotifications/UserNotifications.h>
#include "notifier_darwin.h"

@interface LandlineBannerDelegate : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation LandlineBannerDelegate
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
       willPresentNotification:(UNNotification *)notification
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))completionHandler {
  completionHandler(UNNotificationPresentationOptionBanner);
}
@end

void LandlineNotify(const char *title, const char *body) {
  NSBundle *bundle = [NSBundle mainBundle];
  if (bundle.bundleIdentifier == nil || ![bundle.bundlePath hasSuffix:@".app"]) {
    return;
  }
  NSString *titleText = [NSString stringWithUTF8String:title];
  NSString *bodyText = [NSString stringWithUTF8String:body];
  if (titleText == nil || bodyText == nil) {
    return;
  }
  static LandlineBannerDelegate *delegate;
  static dispatch_once_t once;
  UNUserNotificationCenter *center = [UNUserNotificationCenter currentNotificationCenter];
  dispatch_once(&once, ^{
    delegate = [[LandlineBannerDelegate alloc] init];
    center.delegate = delegate;
  });
  [center requestAuthorizationWithOptions:UNAuthorizationOptionAlert
                        completionHandler:^(BOOL granted, NSError *error) {
    if (!granted) {
      return;
    }
    UNMutableNotificationContent *content = [[UNMutableNotificationContent alloc] init];
    content.title = titleText;
    content.body = bodyText;
    UNNotificationRequest *request = [UNNotificationRequest requestWithIdentifier:[[NSUUID UUID] UUIDString]
                                                                          content:content
                                                                          trigger:nil];
    [center addNotificationRequest:request withCompletionHandler:nil];
  }];
}
