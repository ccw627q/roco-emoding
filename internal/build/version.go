// Package build 是发布版本的唯一真源。
// winres/winres.json 的 file_version/product_version 必须与这里一致
// (见 version_test.go);exe 资源是编译期数据,读不到这里的常量,所以靠测试兜住。
package build

const Version = "1.0.0"
