# 验证与复现

仓库维护正式验收结论。Go 测试、测试辅助代码、固定输入和独立预期保存在仓库外的本地自测副本。

## 仓库检查

在仓库根目录运行以下命令：

```bash
make check
make check-generated
make check-wire
```

`make check` 执行错误码一致性、分层依赖边界检查、`go vet` 与命令行程序构建。`make check-generated` 核对 Thrift 生成结果，`make check-wire` 核对 Wire 生成结果，工具版本见[工程规范](Agents.md)。修改依赖注入时执行 `make wire`。

## 本地自测

在具备测试代码和样例的隔离副本上运行 Go 竞态、完整 API 响应比对、MySQL 集成及性能检查。使用专用 MySQL，测试账号需要在该实例上创建和删除临时测试库的权限。既有验收范围见[M1 接口验收](m1-api-acceptance.md)和[M2 统一验收](m2-acceptance.md)。

部署自测使用空卷启动 Compose，再按照[README](../README.md)用本地 CSV 验证账户创建、导入与查询。规则切换、重建和恢复检查见[技术方案](technical-design.md)。测试日志和响应副本留在本地。
