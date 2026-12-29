<h1 align="center">AICE</h1>

<p align="center">
  <strong>面向长期软件维护的开源 Coding Agent Harness</strong>
</p>

<p align="center">
  <a href="https://go.dev/"><img src="https://img.shields.io/github/go-mod/go-version/ch1lam/aice-cli" alt="Go version"></a>
  <a href="./LICENSE"><img src="https://img.shields.io/github/license/ch1lam/aice-cli" alt="License"></a>
  <a href="https://github.com/ch1lam/aice-cli/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/ch1lam/aice-cli/ci.yml?branch=main&amp;label=build" alt="Build status"></a>
  <a href="https://github.com/ch1lam/aice-cli/releases/latest"><img src="https://img.shields.io/github/v/release/ch1lam/aice-cli" alt="Latest release"></a>
</p>

<p align="center">
  <img src="./assets/aice-header.png" alt="AICE coding agent" width="900">
</p>

<p align="center">
  <a href="./README.md">English</a> · 简体中文<br>
  <a href="#快速开始">快速开始</a> · <a href="./docs/README.md">文档</a> · <a href="./ROADMAP.md">Roadmap</a> · <a href="./CONTRIBUTING.md">参与贡献</a>
</p>

## 安装

AICE 使用 Go 编写，以单个二进制分发，支持 macOS（Apple 芯片）、Linux 和 Windows，
安装发行版无需 Go 工具链。

macOS 或 Linux：

```sh
curl -fsSL https://raw.githubusercontent.com/ch1lam/aice-cli/main/scripts/install.sh | sh
```

Windows PowerShell：

```powershell
iwr -useb https://raw.githubusercontent.com/ch1lam/aice-cli/main/scripts/install.ps1 | iex
```

AICE 会按需准备辅助工具，浏览器和桌面自动化另有平台要求。
详细说明、手动下载和源码构建见[安装文档](./docs/installation.md)。使用 `aice update` 升级。

## 快速开始

在项目目录打开终端：

```sh
cd /path/to/project
aice
```

1. 执行 `/login`，通过 API Key 或受支持的订阅账号配置模型服务。
2. 执行 `/model` 选择模型。
3. 输入任务，例如：

```text
介绍这个项目的代码结构，告诉我应该从哪里开始阅读。
```

- 输入 `@src/main.go` 引用文件；使用视觉模型时，通过 `Ctrl+V` 或 `Alt+V` 粘贴图片。
- 执行中按 Enter 补充要求，Tab 排队后续任务，Esc 中断运行。
- 用 `/resume` 恢复历史会话、`/settings` 修改设置，`/help` 或 `?` 查看命令和快捷键。

交互式偏好更改会保存到用户设置。重启后，命令行参数、环境变量或已信任的项目设置
仍可覆盖这些偏好；详见[配置优先级与生命周期](./docs/configuration.md#configuration-lifetimes)。

配置好模型服务后，可通过 `--print` 执行非交互任务或接入脚本：

```sh
aice --print "总结这个仓库中的代码变更。"
```

添加 `--output-format json` 输出 NDJSON 事件，或用 `--session <path>` 保存或恢复会话。
Print 模式不弹出交互式授权提示：默认的 auto 模式由分类器决定可审查的调用，仍需人工确认的调用一律拒绝。详见 [CLI 参数](./docs/configuration.md#command-line-options)。

## 适合谁？

面向需要长期维护和持续演进代码库的开发者与项目维护者，
以代码质量为目标，关注可读性、可测试性和后续修改的成本。

| 工作 | 示例请求 |
| --- | --- |
| 日常开发 | “遵循项目约定实现这个功能，补充测试和文档。” |
| 渐进式重构 | “在保持行为不变的前提下简化这个模块，并用测试验证。” |
| 大型代码库重构 | “梳理依赖关系，制定迁移步骤，分阶段修改并验证。” |
| 文档维护 | “对照代码检查文档，删除过时内容，重新组织使用指南。” |

## 当前能力

AICE 提供模型调用、工具执行、上下文与会话管理，通过 TUI 和非交互 CLI 使用。

- **选择适合的模型。** 支持 OpenAI、Claude、DeepSeek、Kimi 等模型服务，以及自定义 OpenAI 兼容端点。详见[支持的服务与登录方式](./docs/configuration.md#credentials-and-connection-overrides)。
- **操作代码库。** 读取、搜索和编辑文件，执行 Shell 命令、构建和测试，并可把服务或长时间构建作为[后台任务](docs/execution-sessions.md#background-tasks)运行；调研类任务可委派给只返回结论的 [subagent](docs/execution-sessions.md#subagents)，subagent 可在后台并行运行，TUI 实时显示每个 subagent 正在做什么，并可进入查看或停止任意一个，可通过消息追问或纠正而无需从头开始，后台写入方在独立的 git worktree 中工作，改动以分支形式交回。
- **随时参与。** 引用文件、粘贴截图，执行中补充要求、排队后续任务或中断运行。
- **随时继续工作。** 搜索和恢复历史会话，从之前的消息创建分支；自动上下文压缩支持较长的任务。
- **扩展工作流。** 通过 [MCP](./docs/mcp.md) 接入外部工具，通过 [Agent Skills](./docs/configuration.md#agent-skills) 复用任务指令。

## 工具与集成

| 能力 | 配置入口与文档 |
| --- | --- |
| 联网搜索与网页抓取 | `/web` — 支持的模型使用 provider 原生搜索，另可配置 Exa 或 DeepSeek 搜索和公开网页抓取；[指南](./docs/web.md) |
| 浏览器自动化 | `/browser` — 将 agent-browser 设置为普通 MCP 服务 `user:browser`，支持 macOS/Linux；[指南](./docs/browser.md) |
| Computer Use | `/desktop` — 将 Cua Driver 设置为普通 MCP 服务 `user:cua`；[Computer Use](./docs/desktop.md) |
| MCP 服务 | `/mcp` 或 `aice mcp` — 接入外部工具与资源；[指南](./docs/mcp.md) |
| 编辑器与评测框架 | `aice acp` — 通过 Agent Client Protocol 提供 AICE；[指南](./docs/acp.md) |
| Agent Skills | `/skills` — 查看启动时加载的 `SKILL.md` 列表；变更 Skills 后需重启；[指南](./docs/configuration.md#agent-skills) |

工具使用当前用户的本机权限执行，工作目录不是操作系统沙箱。
工作目录内的常规读写和命令直接执行；访问工作目录外、外发、破坏性或提权命令需要确认，凭据文件一律拒绝。
设置中的 `permissions` 规则可以对指定命令和路径设为允许、询问或拒绝（不适用于 MCP 和联网工具，它们有各自的权限）。
默认由动作分类器代你处理大部分确认（`permission_mode: auto`）；设为 `default` 则改为询问你，详见 [auto mode](./docs/execution-sessions.md#auto-mode)。
模型请求会将任务上下文发送给你配置的模型服务。处理敏感项目之前，请了解
[工具权限](./docs/execution-sessions.md#tool-execution-boundary)和 [Project Trust](./docs/project-trust.md)。

## Roadmap

接下来的重点是让项目在持续修改中保持意图、代码、测试与文档一致（改动时检查、里程碑审计、经过校准的模型判断），其次是认证与连接管理、日常使用的可靠性、代码质量评估和软件维护工作流。
之后的方向包括共用运行时的多种界面、MCP 规范对齐、云端 Agent Bot 和 Harness 自主改进。
当前基础、优先事项和未来计划见 [Roadmap](./ROADMAP.md)。

## 文档与社区

- [文档索引](./docs/README.md)：安装、配置、工具集成与架构。
- [Issues](https://github.com/ch1lam/aice-cli/issues/new/choose)：提问、报告问题或提出建议，中英文均可。
- [贡献指南](./CONTRIBUTING.md)：开发环境、验证要求与 PR 流程。
- [安全政策](./SECURITY.md)与[行为准则](./CODE_OF_CONDUCT.md)：报告渠道和社区约定。
- [Releases](https://github.com/ch1lam/aice-cli/releases)：下载和版本更新说明。

AICE 由 [@ch1lam](https://github.com/ch1lam) 维护，目前仍在开发中，
稳定版发布前 Session 与配置格式可能变化。

## 许可证

[Apache-2.0](./LICENSE)。
