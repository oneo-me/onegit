package main

import "strings"

// text is the window's string zh, which is Chinese, in its language:
// Chinese for a Chinese one and English otherwise.
func (s *settings) text(zh string) string {
	if strings.HasPrefix(strings.ToLower(s.language()), "zh") {
		return zh
	}
	if en, ok := english[zh]; ok {
		return en
	}
	return zh
}

var english = map[string]string{
	"搜索项目与设置": "Search projects and settings", "搜索…": "Search…", "搜索项目与设置…": "Search projects and settings…", "命令面板": "Command palette", "没有匹配的项目或设置": "No matching projects or settings",
	"正在读取 worktree…": "Loading worktrees…", "读取 worktree 失败：": "Could not load worktrees: ",
	"置顶": "Pinned", "未分组项目": "Ungrouped Projects", "置顶项目": "Pin", "取消置顶": "Unpin",
	"移到分组": "Move to Group", "新建分组…": "New Group…", "新建分组": "New Group", "重命名分组…": "Rename Group…", "重命名分组": "Rename Group",
	"删除分组": "Delete Group", "分组名称": "Group name", "创建": "Create", "重命名": "Rename", "取消": "Cancel",
	"打开文件夹": "Open Folder", "移除项目": "Remove Project", "恢复已移除的项目": "Restore Removed Projects",
	"无法打开目录": "Could not open folder", "图标": "Icon", "选择图片…": "Choose Image…", "选择 Emoji…": "Choose Emoji…", "选择 Emoji": "Choose Emoji", "恢复默认图标": "Reset Icon",
	"选择项目图标": "Choose project icon", "图片": "Images", "无法使用该图片": "Could not use this image", "已移除项目": "Project removed", "撤销": "Undo",
	"添加": "Add", "刷新": "Refresh",
	"添加现有仓库…": "Add Existing Repository…", "添加现有仓库": "Add Existing Repository", "无法添加仓库": "Could not add repository", "所选目录不是有效的 Git 仓库。": "The selected folder is not a valid Git repository.",
	"克隆仓库…": "Clone Repository…", "克隆仓库": "Clone Repository", "克隆": "Clone", "远程仓库地址": "Remote URL", "目标目录": "Destination folder", "选择目标目录": "Choose destination folder", "浏览…": "Browse…", "文件夹名称（可选）": "Folder name (optional)", "默认使用仓库名称": "Defaults to repository name", "克隆仓库失败": "Could not clone repository", "已克隆仓库": "Repository cloned",
	"初始化仓库…": "Initialize Repository…", "初始化仓库": "Initialize Repository", "初始化": "Initialize", "文件夹": "Folder", "选择文件夹": "Choose folder", ".gitignore 模板": ".gitignore template", "无": "None", "初始化仓库失败": "Could not initialize repository", "已初始化仓库": "Repository initialized",
	"（已不存在）":        " (missing)",
	"读取状态失败：":       "Could not load state: ",
	"保存状态失败：":       "Could not save state: ",
	"请在设置中选择项目父目录。": "Choose a project parent folder in Settings.",
	"扫描未完成：":        "Scan incomplete: ",
	"未找到 Git 项目。":   "No Git projects found.",
	"Git 项目":        "Git project",
	"从侧边栏选择项目。分支状态与实时更新将在后续实现。": "Select a project in the sidebar. Branch status and live updates are coming later.",
	"语言偏好": "Language preference",
	"设置":   "Settings", "设置…": "Settings…", "关闭设置": "Close settings",
	"主题": "Theme", "主题偏好": "Theme preference", "浅色": "Light", "深色": "Dark", "跟随系统": "System",
	"通用": "General", "应用": "Application", "项目": "Projects", "外观": "Appearance", "语言": "Language",
	"修改后立即生效，并自动保存。": "Changes apply immediately and are saved automatically.",
	"与侧边栏底部的主题选项同步。": "Shared with the theme menu at the bottom of the sidebar.",
	"项目父目录": "Project parent directory", "尚未选择目录": "No directory selected", "选择目录…": "Choose folder…",
	"选择项目父目录": "Choose project parent directory", "选择你常用的项目所在的父目录。": "Choose the parent folder containing your usual projects.", "选择": "Choose",
	"读取设置失败：": "Could not load settings: ", "选择目录失败：": "Could not choose folder: ", "无法访问所选目录：": "Could not access folder: ", "请选择文件夹。": "Please choose a folder.",
	"无法确定设置保存位置。": "Could not determine where to save settings.", "保存失败，设置未更改：%v": "Could not save; settings remain unchanged: %v",
	"搜索设置": "Search settings", "搜索设置…": "Search settings…", "设置分类": "Settings category", "搜索结果": "Search results", "没有匹配的设置": "No matching settings",
	"工具": "Tools", "终端": "Terminal", "开发工具": "Development tool", "自动": "Automatic", "自动（%s）": "Automatic (%s)", "%s（未安装）": "%s (not installed)", "不显示": "Don't show",
	"外部差异与合并工具": "External diff & merge tools", "外部差异工具": "External diff tool", "外部合并工具": "External merge tool", "自定义": "Custom", "自定义命令模板": "Custom command template",
	"未配置外部差异工具": "No external diff tool configured", "请在“设置 → 工具”中选择外部差异工具。": "Choose an external diff tool in Settings → Tools.",
	"未配置外部合并工具": "No external merge tool configured", "请在“设置 → 工具”中选择外部合并工具。": "Choose an external merge tool in Settings → Tools.",
	"无法打开仓库": "Could not open repository", "无法打开链接": "Could not open URL",
	"自定义命令": "Custom Commands", "保存自定义命令失败": "Could not save custom commands", "名称和脚本不能为空。": "Name and script are required.",
	"新建命令…": "New Command…", "添加预设模板": "Add Starter Templates", "预设模板已全部添加": "All starter templates are already added", "已添加 %d 个预设模板": "Added %d starter templates",
	"导入 Fork JSON…": "Import Fork JSON…", "导入 Fork 自定义命令": "Import Fork custom commands", "导入": "Import", "导入失败": "Import failed", "未找到可导入的自定义命令": "No importable custom commands found",
	"已导入 %d 条自定义命令": "Imported %d custom commands", "%d 条警告": "%d warnings",
	"尚未配置自定义命令。": "No custom commands configured yet.", "删除": "Delete",
	"Shell 脚本": "Shell Script", "打开链接": "Open URL", "仓库": "Repository", "提交": "Commit", "引用": "Ref", "分支": "Branch", "标签": "Tag", "贮藏": "Stash",
	"新建自定义命令": "New Custom Command", "编辑自定义命令": "Edit Custom Command", "名称": "Name", "例如：查看提交统计": "e.g. Show Commit Stats",
	"动作类型": "Action", "作用目标": "Target", "脚本或链接模板": "Script or URL template", "等待执行完成": "Wait for exit", "显示输出": "Show output",
	"输入参数（可选）": "Input fields (optional)", "添加参数": "Add Input", "变量名": "Variable name", "显示标签": "Label", "输入类型": "Type",
	"文本": "Text", "下拉选项": "Select", "文件路径": "File path", "默认值（可选）": "Default value (optional)", "选项（逗号分隔）": "Options (comma-separated)",
	"保存": "Save", "运行": "Run", "正在运行…": "Running…", "已取消": "Cancelled", "退出码 %d：%s": "Exit code %d: %s", "已完成（退出码 %d）": "Finished (exit code %d)", "（无输出）": "(no output)",
	"在 %s 中打开": "Open in %s", "在 GitHub 上打开": "Open on GitHub", "在 %s 上打开": "Open on %s", "无法打开 %s": "Could not open %s",
	"抓取": "Fetch", "刷新状态": "Refresh Status", "抓取 %s 失败": "Could not fetch %s", "抓取分组失败": "Could not fetch group",
	"在文件管理器中打开": "Open in File Manager", "在终端中打开": "Open in Terminal", "在外部编辑器中打开": "Open in External Editor",
	"复制路径":   "Copy Path",
	"在此处克隆…": "Clone Here…", "在此处初始化…": "Initialize Here…",
	"全部抓取": "Fetch All", "取消全部置顶": "Unpin All",
	"未配置外部编辑器": "No external editor configured", "请在“设置 → 工具”中选择开发工具。": "Choose a development tool in Settings → Tools.",
	"未配置终端": "No terminal configured", "请在“设置 → 工具”中选择终端。": "Choose a terminal in Settings → Tools.",
	"切换侧边栏": "Toggle sidebar", "调整侧边栏宽度": "Resize sidebar", "尚未接入仓库": "No repositories connected",
	"欢迎使用 Onegit": "Welcome to Onegit", "在一个地方查看多个 Git 仓库与 worktree。": "View multiple Git repositories and worktrees in one place.",
	"应用已初始化。仓库接入、分支状态与实时更新将在后续实现。": "The app is ready. Repository integration, branch status and live updates are coming later.",
	"文件": "File", "编辑": "Edit", "显示": "View", "窗口": "Window", "关闭": "Close",
}
