# orgmaid

[![CI](https://github.com/ParadiseWitch/orgmaid/actions/workflows/ci.yml/badge.svg)](https://github.com/ParadiseWitch/orgmaid/actions/workflows/ci.yml)

一个个人日志 TUI 程序。

像程序日志一样记录自己的各项事务和耗时。数据存为 org-mode 格式，纯文本，随时可以用 Emacs 或其他编辑器打开。

**名字来源**：org-mode + maid，一个帮你打理 org-mode 日志的小助手。

<p align="center">
  <img src="docs/screenshot.png" alt="orgmaid 运行截图" width="720">
  <img src="docs/date.png" alt="orgmaid 运行截图" width="720">
</p>

在 herdr 中使用：

<p align="center">
  <img src="docs/use_in_herdr.png" alt="orgmaid 在 herdr 中使用" width="720">
</p>

## 安装

### 脚本安装

macOS / Linux：

```sh
curl -fsSL https://raw.githubusercontent.com/ParadiseWitch/orgmaid/main/install.sh | bash
```

Windows PowerShell：

```powershell
irm https://raw.githubusercontent.com/ParadiseWitch/orgmaid/main/install.ps1 | iex
```

### 下载二进制

从 [Releases](https://github.com/ParadiseWitch/orgmaid/releases) 下载对应平台的文件：

| 平台                  | 文件                        |
| --------------------- | --------------------------- |
| macOS (Apple Silicon) | `orgmaid-darwin-arm64`      |
| macOS (Intel)         | `orgmaid-darwin-amd64`      |
| Linux x64             | `orgmaid-linux-amd64`       |
| Linux arm64           | `orgmaid-linux-arm64`       |
| Windows x64           | `orgmaid-windows-amd64.exe` |

macOS：

```sh
chmod +x orgmaid-darwin-arm64
sudo mv orgmaid-darwin-arm64 /usr/local/bin/orgmaid
```

Windows PowerShell：

```powershell
Move-Item orgmaid-windows-amd64.exe $HOME\bin\orgmaid.exe
```

### 从源码构建

需要 Go 1.24 或更新版本。

```sh
git clone https://github.com/ParadiseWitch/orgmaid.git && cd orgmaid
make build                          # 产物在 dist/orgmaid
cp dist/orgmaid /usr/local/bin/     # 或任何在 PATH 里的目录
```

交叉编译 Windows 版本（在 macOS/Linux 上也能构建）：

```sh
make build-windows   # 产物在 dist/orgmaid-windows-amd64.exe
```

### 更新与卸载

装好之后：

```sh
orgmaid version      # 打印版本号
orgmaid update       # 检查最新 Release，下载校验后替换自身
orgmaid uninstall    # 删除 orgmaid 本体（会先确认；日志与配置保留）
```

## 运行

```sh
orgmaid                        # 打开今天的日志
orgmaid -v                     # 打印版本号（-version 同效，子命令 version 亦可）
orgmaid -date 2026-08-01       # 打开指定日期，也可写 20260801
orgmaid -file ~/notes/time.org # 换一个数据文件
```

默认数据文件是 `~/.orgmaid/orgmaid.org`，目录和文件都会在第一次保存时自动创建。

## 数据格式

数据文件使用 org-mode 格式：

```org
* 2026-08-01
** 日志事项1内容
   CLOCK: [2026-08-01 六 09:00]--[2026-08-01 六 10:21]
** TODO 写周报                                                  :work:
   SCHEDULED: <2026-08-01 六 00:00>
   DEADLINE: <2026-08-05 三 00:00>
** ING 重构数据层                                                 :dev:
   CLOCK: [2026-08-01 六 10:30]--[2026-08-01 六 11:21]
** DONE 买菜                                                     :life:

* 2026-08-02
** 只写了内容，没有时间
```

- 状态关键字可选，`TODO`（待办）、`ING`（进行中）、`DONE`（已完成）；`ING` 不是 org-mode 的默认关键字，在 Emacs 里用 `org-todo-keywords` 加上就能识别
- `SCHEDULED:` / `DEADLINE:` 是排期，各占一行写在条目下面，也可以都不写
- `CLOCK:` 记录耗时，起止共用一行
- 旧的 `- START:` / `- END:` 写法仍能读入，但程序保存时会改写成 `CLOCK:`
- `:tag1:tag2:` 是可选的标签，写在行末
- 名字以 `#` 开头的标签（文件里写成 `:#项目X:`）在行里渲染成**两端圆头的彩色按钮**（powerline 半圆收口、加粗、名字用深色字），每个标签的颜色由名字决定、始终不变；补全框和改名弹窗里也用它自己的颜色标出。其余标签仍按原样跟在内容后面（`:bug:work:`，不加粗、不上底色）。圆头字形来自 Nerd Font，和界面其它图标同源
- 按 `,` 编辑标签时，光标落在新标签的起点；开始打字后下方弹出补全框，按前缀列出文件里已有的标签（中文标签同样识别，输入完整的标签名也会列出来），`↑` / `↓` 移动，**只有 `Tab` 接受补全**（填入并留在编辑里继续写下一个），点击选项也能填入；`Enter` 只保存、不改动你打的字；`Esc` 同样保存
- `R` 批量改名：弹窗里列出**光标这一行**的标签（`↑`/`↓` 选，或输入筛选），回车后填新名字，整份文件里带该标签的**每一行**都会替换；新名字留空并回车即删除该标签。`R` 是全局替换，`,` 只改光标所在的那一行；本行没有标签时按 `R` 会提示先移到有标签的行

## 待办视图

排了期或标了状态的事项有两个去处：

- **日志页顶部的今日待办区**：列出别的日期里 `SCHEDULED`~`DEADLINE` 覆盖当天、状态是 `TODO` 或 `ING` 的事项。只有一边日期时另一边视为无限，两边都没有就每天都提醒；当天自己记录的行不重复出现，区块最多六行。在当日第一行按 `k` 把光标移进区块，就能像当天的行一样改状态、内容、时间和标签，改动落在它记录的那一天；`→` 直接打开那一天。
- **全局待办视图**（`T`）：跨日期列出所有带状态或带排期的事项，按记录日期倒序，同一天按开始时间倒序，无开始时间的事项排在当天最后；`f` / `F` 在全部与各个状态之间筛选。

## 搜索

日志页按 `/` 打开搜索页：输入即筛选，**跨所有日期**同时匹配内容与标签（忽略大小写），结果按日期从新到旧排列，每行带日期、状态和标签。`↑` / `↓`（或 PgUp/PgDn）选择，`Enter` 跳到那一条所在的日期并把光标放到那一行，`Esc` 返回；鼠标单击选行、双击打开。

快捷键在各页面按 `?` 查看。

## 鼠标

滚轮走的是 `j` / `k` 那个光标，单击把光标落到指针所在的那一行、那一列，双击内容打开编辑——在日期列表和 TODO 列表上，双击就是那里的 `Enter`。编辑中点文字移动光标，点别处先提交这一行。今日待办区行末的日期可以单击，直接打开它记录的那一天。

程序接管鼠标后，终端自己的框选复制要按住 `Shift`；`y` / `Y` 仍按 org-mode 格式把条目写进系统剪贴板。

## 开发

```sh
make test    # go test ./...
make vet     # go vet ./...
make fmt     # gofmt -w .
make dist    # 同时构建本机版和 Windows 版
make clean   # 删掉 dist/
```
