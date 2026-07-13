# Mikiko Pool 独立仓库迁移设计

## 目标

将 sub2api `custom_main` 中的 Mikiko Pool 独立子项目完整迁移到 `account_pool_console` 仓库根目录，使目标仓库可以独立测试、构建和运行，并从 sub2api Git 树中移除所有 Mikiko Pool 源码和专属方案文档。

## 迁移边界

迁移内容：

- `mikiko-pool/` 下全部已跟踪源码、测试、脚本和文档。
- sub2api `docs/plans/` 下所有 8 份 Mikiko Pool 专属设计与实施文档。
- 未跟踪但不含敏感信息的源码文件，如后续检查发现则单独评估。

不迁移内容：

- SQLite 数据库、JSON 状态、coverage、构建产物、发布压缩包和日志。
- `mikiko-pool/docs/测试数据.txt`。该文件包含疑似真实 Token、账号和密码，仅保留在本机且不进入任何 Git 历史。

## 目标布局

`mikiko-pool/` 的内容提升到 `account_pool_console` 根目录：

```text
account_pool_console/
  backend/
  frontend/
  scripts/
  e2e/
  docs/
  package.json
  README.md
  .gitignore
```

产品名称、二进制名和环境变量继续使用 Mikiko Pool，仓库与 Go module 身份改为 `account_pool_console`。Go module 路径统一为 `github.com/FatBallFish/account_pool_console/backend`。

## sub2api 摘除策略

- 删除所有已跟踪的 `mikiko-pool/` 文件。
- 删除 sub2api 根 `docs/plans/` 下的 Mikiko Pool 专属文档；这些文件迁移到目标仓库。
- 在 sub2api 根 `.gitignore` 添加 `/mikiko-pool/`，使本地敏感测试数据和历史运行产物不会被误提交。
- 不修改 sub2api 业务代码，因为 Mikiko Pool 当前是独立 Go module 和静态前端，不被 sub2api 构建导入。

## Git 历史策略

1. 目标仓库 `main` 先提交本设计，再提交独立项目导入。
2. sub2api `custom_main` 先提交并推送摘除变更，满足可审计迁移要求。
3. 以 `merge-base(custom_main, origin/main)` 为父提交，将所有二开改动压缩为一个提交。
4. 压缩前创建本地 `backup/custom_main-before-account-pool-extract-*` 分支。
5. 使用 `git push --force-with-lease origin custom_main`，确保远端未被第三方并发更新。

## 验证标准

目标仓库：

- `npm test`
- `cd backend && go test ./...`
- `cd backend && go build ./cmd/mikiko-pool-sync ./cmd/mikiko-pool-server`
- `cd frontend && npm run build`
- `npm run test:e2e`

sub2api：

- Git 树中不存在 `mikiko-pool/` 或 Mikiko Pool 专属方案文档。
- 后端、老前端、新前端的项目原生测试与构建不因摘除而失败。
- 压缩后 `origin/main..custom_main` 恰好一个提交，且压缩前后最终树一致。
