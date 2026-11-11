// iOS 的 Swift Darwin 模块不导出 _dyld_image_count/_dyld_get_image_name,
// 必须经桥接头引入 C 声明才能在 Swift 里调用(1.0.6(8) 构建失败的原因)。
#include <mach-o/dyld.h>
