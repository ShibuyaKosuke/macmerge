#import <AppKit/AppKit.h>
#import <objc/runtime.h>
#include <string.h>

// 候補ウィンドウを出す位置（ウィンドウの中身の左上から）
static double caretX, caretY, caretH;

static NSView<NSTextInputClient> *glfwView(void) {
    NSView *view = [[NSApp keyWindow] contentView];
    Class cls = NSClassFromString(@"GLFWContentView");
    if (cls == Nil || ![view isKindOfClass:cls]) {
        return nil;
    }
    return (NSView<NSTextInputClient> *)view;
}

// GLFW は候補ウィンドウの位置として常に画面の左下を返すので、カーソルの位置を返すものに置き換える。
static NSRect caretRect(id self, SEL cmd, NSRange range, NSRangePointer actual) {
    NSView *view = self;
    NSRect r = NSMakeRect(caretX, NSHeight([view bounds]) - caretY - caretH, 0, caretH);
    return [[view window] convertRectToScreen:[view convertRect:r toView:nil]];
}

// 変換中の文字列を返す。変換中でなければ NULL。呼び出し側で free する。
char *macmergeMarkedText(void) {
    @autoreleasepool {
        NSView<NSTextInputClient> *view = glfwView();
        if (view == nil || ![view hasMarkedText]) {
            return NULL;
        }
        NSString *text = @"";
        Ivar ivar = class_getInstanceVariable([view class], "markedText");
        if (ivar != NULL) {
            id marked = object_getIvar(view, ivar);
            if ([marked isKindOfClass:[NSAttributedString class]]) {
                text = [marked string];
            }
        }
        const char *utf8 = [text UTF8String];
        return strdup(utf8 != NULL ? utf8 : "");
    }
}

void macmergeClearMarkedText(void) {
    @autoreleasepool {
        [glfwView() unmarkText];
    }
}

void macmergeDiscardMarkedText(void) {
    @autoreleasepool {
        NSView<NSTextInputClient> *view = glfwView();
        [[view inputContext] discardMarkedText];
        [view unmarkText];
    }
}

void macmergeSetCaret(double x, double y, double h) {
    static BOOL installed = NO;
    caretX = x;
    caretY = y;
    caretH = h;
    if (!installed) {
        Class cls = NSClassFromString(@"GLFWContentView");
        Method m = class_getInstanceMethod(cls, @selector(firstRectForCharacterRange:actualRange:));
        if (m != NULL) {
            method_setImplementation(m, (IMP)caretRect);
            installed = YES;
        }
    }
}
