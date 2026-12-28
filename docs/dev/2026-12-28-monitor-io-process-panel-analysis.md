# 监控面板扩展分析

日期：2026-12-28

## 结论

这两项功能都可以在不向宿主机安装 agent、不安装软件、不写入宿主机文件、不修改内核参数的前提下实现。现有 uniTerm 已有 SSH `MonitorSession`、3 秒性能轮询、POSIX/Windows/macOS 分支和完整进程页，适合在现有监控会话上扩展数据字段与交互。

建议分成两个增量功能交付：

1. 先增加磁盘 I/O 采样和磁盘详情弹窗。Linux 使用 `/sys/class/block/*/stat` 或 `/proc/diskstats` 的累计计数，按两次采样的差值计算 iostat 风格指标。
2. 再增加侧栏进程 Top 小面板。复用现有进程数据模型和完整进程页排序逻辑，新增一个可复用的进程面板弹窗。

## 当前实现基线

| 范围 | 当前实现 | 对扩展的影响 |
| --- | --- | --- |
| 监控会话 | `backend/session/monitor_session.go` 的 `MonitorSession`，性能轮询周期为 3 秒 | 可在已有会话中增加磁盘 I/O 和 Top 进程字段 |
| 性能数据 | `collectPerformance` 通过 POSIX 脚本读取 `/proc/stat`、`/proc/meminfo`、`df`、网卡计数，再由 Go 计算差值 | 磁盘 I/O 可沿用同一套累计计数与差值模型 |
| 侧栏 | `frontend/src/components/MonitorOverviewSidebar.vue` 有 CPU、内存、网络、磁盘和系统信息卡片 | 磁盘行可变成可点击入口，进程卡可放入同一侧栏 |
| 完整监控页 | `frontend/src/components/MonitorTabContent.vue` 已有性能、进程、端口、磁盘等标签 | 现有完整进程页可复用，当前缺少命令行表格列 |
| 进程采集 | POSIX 使用 `ps -eo pid,ppid,user,stat,pcpu,pmem,comm,args --sort=-pcpu`，并把 `args` 映射为 `cmd` | 后端已经有命令行字段，前端只需展示和排序 |
| overview 采集边界 | `pollLoop` 在 `overview` 只采集性能，不采集进程，避免每 3 秒开启额外 SSH channel 执行完整 `ps` | 小面板应增加轻量 Top 采集，完整进程只在弹窗打开时采集 |
| 进程排序 | 完整进程页在前端对过滤后的完整数组排序，并按 200 行懒加载 | 可保留客户端排序，增加 `cmd` 列和命令行搜索 |

## 一、单个磁盘的实时性能指标

### 1.1 不侵入宿主机的实现方式

Linux 主机已经维护块设备的累计 I/O 计数。uniTerm 通过 SSH 执行只读命令，读取这些计数，再在 MonitorSession 内存中保存上一帧，计算当前帧与上一帧的差值。整个过程不需要：

- 安装 `iostat`、sysstat 或其他软件包
- 启动常驻 agent、systemd 服务或后台守护进程
- `sudo`、修改 `/proc` 或 `/sys`
- 写入磁盘、配置文件、临时文件或内核参数

读取 `/sys/class/block/<device>/stat` 通常比依赖 `iostat` 更适合。它是内核导出的累计计数，命令依赖少，BusyBox 和精简发行版也更容易支持。`/proc/diskstats` 可以作为兼容回退。

宿主机仅产生一次只读 SSH 命令和很小的文本输出。SSH 用户通常可以读取这些节点，若目标系统通过权限策略隐藏了设备信息，界面应显示不可用状态并保留容量信息。

### 1.2 挂载点到块设备的映射

侧栏当前展示的是 `df` 返回的挂载点，例如 `/mnt/disk1`，不能直接把挂载点字符串当作设备名。采样流程需要分两步：

1. 用 `df -P` 或已有磁盘列表拿到挂载点和源，例如 `/dev/mapper/data`。
2. 用 `/proc/self/mountinfo` 的 `major:minor`，或 `/sys/dev/block/<major>:<minor>` 的符号链接，解析到对应的 block device，再读取其 `stat`。

建议优先使用 `mountinfo` 的 `major:minor`，因为它对分区、LVM、RAID 和设备映射更稳定。解析时要处理 mountinfo 中的 `\\040` 等路径转义，也要保留同一挂载点的最上层挂载语义。

以下类型不一定有可对应的块设备，应返回 `supported=false` 或空指标：

- `tmpfs`、`overlay`、`proc`、`sysfs`、`cgroup2`
- NFS、SMB 等网络文件系统
- 容器 overlay 的虚拟挂载点
- `df` 能看到但底层设备已脱离的异常挂载

对 `/dev/mapper/*`、`/dev/md*` 和分区，第一版建议展示挂载点直接对应的设备统计。若以后需要展示物理盘聚合，再单独增加 `slaves` 展开，避免把同一 I/O 在设备树中重复计算。

### 1.3 推荐的数据字段

建议为单个磁盘返回以下字段。累计字段便于诊断，速率字段便于直接展示：

```text
mountPoint
source
device
supported
readBytesPerSec
writeBytesPerSec
readOpsPerSec
writeOpsPerSec
readAwaitMs
writeAwaitMs
awaitMs
aquSz
utilPct
inFlight
readBytesTotal
writeBytesTotal
sampleSec
```

Linux `stat` 的主要字段和计算方式如下。sector 固定按 512 字节换算，不按文件系统块大小换算。

```text
readOpsPerSec  = Δread_ios / Δseconds
writeOpsPerSec = Δwrite_ios / Δseconds
readBytesPerSec  = Δread_sectors * 512 / Δseconds
writeBytesPerSec = Δwrite_sectors * 512 / Δseconds
readAwaitMs  = Δread_ticks / Δread_ios
writeAwaitMs = Δwrite_ticks / Δwrite_ios
awaitMs      = (Δread_ticks + Δwrite_ticks) / (Δread_ios + Δwrite_ios)
aquSz        = Δtime_in_queue / (1000 * Δseconds)
utilPct      = 100 * Δio_ticks / (1000 * Δseconds)
```

要处理以下情况：

- 第一次采样没有上一帧，只显示 `--` 或 0，不显示虚假的速率。
- 设备重置、重新挂载或计数器回退时丢弃这一帧差值并重新建立基线。
- 完成数为 0 时，`await` 显示 `--`。
- 计数器是累计值，跨设备、跨分区不能直接相加。
- `%util` 在现代 SSD、RAID 和其他并行设备上只能表示块层有 I/O 的时间，不能当作设备性能上限或饱和结论。

### 1.4 交互建议

侧栏的每个可支持挂载点整行可点击，点击后打开“磁盘性能”弹窗。弹窗顶部固定显示：

- 挂载点、源设备、文件系统
- 容量、已用、使用率
- 当前读取和写入速率

主体显示实时指标卡和最近一段时间的折线：

- 读速率、写速率
- 读 IOPS、写 IOPS
- `await`
- 队列深度 `aqu-sz`
- `%util`
- `in-flight`

弹窗打开时才启用目标磁盘 I/O 采样，关闭后停止采样。这样不改变普通监控页面的开销，也不会为了一个侧栏列表持续读取所有块设备。现有性能轮询是 3 秒，第一版可以沿用 3 秒并明确标注采样间隔。若需要更接近 `iostat 1` 的体验，再在弹窗打开期间将目标磁盘采样周期切换到 1 秒。

建议新增一个监控会话级的目标字段，例如 `diskIOTarget`，而不是把磁盘选择写入连接配置。前端通过现有 App 绑定设置目标挂载点，后端在内存中保存目标并随会话关闭清除。需要同步更新 Go 导出方法、bindings 和 serverpolicy。

### 1.5 平台边界

Linux 是这项需求的主路径，可以直接使用块层计数。macOS 没有同样的 `/sys/class/block`，可以在后续平台分支中使用系统自带 `iostat` 的只读输出或 `diskutil` 辅助信息。Windows 可使用 PowerShell 的 `Get-Counter` 或系统性能计数器。建议第一版先把 Linux 指标模型和 UI 做稳定，再将同一前端字段映射到 macOS/Windows，无法提供的字段显示 `--`，不要伪造 Linux 语义。

## 二、FinalShell 风格的进程 CPU、内存和命令面板

### 2.1 现有能力与缺口

后端 POSIX 采集已经返回 `pid`、`ppid`、`user`、`state`、`cpu`、`mem`、`name` 和 `cmd`。完整进程页已经支持搜索、暂停、详情抽屉、发送信号、结束进程确认和前端排序。

当前需要补齐的内容是：

- `overview` 模式没有进程采集，所以侧栏没有 Top 进程数据。
- 侧栏没有进程小面板和弹窗入口。
- 完整进程表没有展示 `cmd` 列，命令行只在详情抽屉中出现。
- 完整进程搜索没有把 `cmd` 纳入匹配条件。
- 完整进程面板需要和小面板共用表格字段、排序和更新逻辑，避免弹窗与标签页两套行为逐渐分叉。

### 2.2 侧栏小面板

建议在侧栏增加一个固定高度的小面板，默认展示 5 至 8 行。列保持截图中的信息密度：

| 列 | 交互 |
| --- | --- |
| 内存 | 允许点击，点击后按内存从大到小排序 |
| CPU | 允许点击，点击后按 CPU 从大到小排序 |
| 命令行 | 仅展示和截断，不参与排序 |

只有 CPU 和内存表头使用红色背景，明确告诉用户这两列可以排序。每次点击只保持降序，不提供升序和取消状态。命令行使用单行省略号，悬浮显示完整值，点击行可以打开完整进程面板。

Top 数据建议取 CPU 前 N 和内存前 N 的并集，再在前端按当前选择排序。这样内存占用高但 CPU 较低的进程不会因为只按 CPU 截断而消失。采集脚本可以分别请求 CPU 和内存排序的前 N 行，或在已有进程采集结果上做受控的 Top 选择。

侧栏只在监控侧栏可见且进程卡启用时采集 Top 数据。它应作为 `performance` payload 的可选 section，或作为单独的 `topProcesses` payload。不要在 `overview` 中无条件执行完整 `ps`，现有代码已经明确避免了这种额外 SSH channel。

### 2.3 点击小面板后的完整进程弹窗

建议把进程表抽成可复用的 `MonitorProcessPanel`，由以下两个宿主使用：

- 监控标签页的“进程”标签
- 侧栏点击后打开的完整进程弹窗

弹窗应复用当前的搜索、暂停、详情抽屉、信号和结束确认逻辑。弹窗打开时，请求后端开启完整进程采集。侧栏仍可保持 CPU、内存、网络和磁盘性能刷新，不能简单把 active tab 从 `overview` 切成 `processes` 后让性能卡片冻结。

后端轮询应支持以下组合：

```text
overview                 性能 + Top 进程
performance              性能
processes                完整进程
overview + processDialog 性能 + Top 进程 + 完整进程
```

完整进程列表仍按当前实现采用 3 秒更新、前端全量过滤和排序、表格 200 行一批懒加载。进程弹窗关闭后立即停止完整列表采集。

### 2.4 完整面板的列和排序

完整面板建议保留现有列并补充命令行列：

```text
PID | 进程名 | 用户 | 状态 | CPU | 内存 | 命令行 | 操作
```

除操作列外，每列都可以从小到大和从大到小排序：

- PID、CPU、内存使用数值比较
- 进程名、用户、状态、命令行使用本地化字符串比较
- 状态列排序使用原始状态值，不要只使用界面显示的首字母
- 新增命令行列参与排序和搜索
- 排序必须作用于完整过滤结果，再切取懒加载页，不能只排当前已渲染的 200 行

小面板的排序规则和完整面板的排序规则应是两个独立状态。小面板只允许 CPU/内存降序，完整面板允许所有数据列双向排序。

### 2.5 命令行数据的处理边界

命令行可能包含令牌、密码、连接串和其他敏感参数。该功能既然需要展示命令行，建议遵守以下边界：

- 只在当前会话内存中传输和保存，不落盘，不写监控日志。
- 小面板默认截断显示，完整值放在详情或可复制区域。
- 继续沿用现有 SSH 用户可见范围。`hidepid`、权限策略或僵尸进程导致不可读时显示空值或 `--`。
- 进程退出或 PID 被复用时，详情操作必须再次校验目标 PID，避免把旧行操作到新进程。

## 推荐实现拆分

### 阶段 A：磁盘 I/O

1. 定义磁盘 I/O payload 和 Linux stat 解析器。
2. 实现挂载点到 `major:minor` / block device 的映射。
3. 在 `MonitorSession` 中加入基线、计数器回退处理和目标磁盘开关。
4. 增加 App 绑定、serverpolicy 和前端事件/状态。
5. 给侧栏磁盘行增加点击入口和详情弹窗。
6. 增加 Linux 解析测试、计数器回退测试、非块文件系统测试和前端点击/刷新测试。

### 阶段 B：进程小面板

1. 抽取进程字段类型和通用排序逻辑。
2. 增加 `topProcesses` 轻量采集，不影响没有打开小面板的会话。
3. 增加侧栏小面板，CPU/内存表头使用红色背景并只支持降序。
4. 抽取完整进程表为可复用组件，支持标签页和弹窗。
5. 增加完整面板的命令行列、命令行搜索和双向列排序。
6. 增加 overview、processDialog 组合轮询测试和前端排序测试。

## 验收标准

### 磁盘

- 点击 `/mnt/disk1` 等挂载点可以打开详情弹窗。
- 弹窗至少显示读写速率、读写 IOPS、await、aqu-sz、%util 和采样时间。
- 第一个采样周期不显示虚假的速率，设备重置后不会出现超大负数或溢出值。
- tmpfs、overlay、网络文件系统等没有块层计数时有明确的不可用状态。
- 关闭弹窗后停止目标磁盘采样，普通监控开销保持可控。
- 目标主机没有新增安装包、服务、配置文件或写入操作。

### 进程

- 侧栏小面板展示 CPU、内存和命令行。
- 只有 CPU、内存表头是红色可排序表头，点击后按从大到小排列。
- 点击小面板可以打开完整进程弹窗，性能卡片仍继续刷新。
- 完整面板的 PID、进程名、用户、状态、CPU、内存和命令行列都能双向排序。
- 排序作用于完整数据集，搜索命令行可以找到对应进程。
- 命令行不写日志、不持久化，进程退出后详情和信号操作给出可理解的失败提示。

## 需要在实现前确认的产品取舍

本文按 Linux SSH 监控为主路径，采样周期沿用现有 3 秒，磁盘弹窗打开时再考虑切换 1 秒。macOS 和 Windows 先保留平台适配接口，不强行把 Linux 的 `%util` 或 await 语义映射成不等价的字段。

本文按“点击小面板打开同一监控工作区中的模态完整面板”理解弹窗需求。完整进程页仍保留原有标签页入口，二者共用数据和排序实现。
