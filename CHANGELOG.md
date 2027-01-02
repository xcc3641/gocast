# Changelog

All notable changes to Gocast are documented in this file. The format is
based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
Gocast follows [Semantic Versioning](https://semver.org/).

The section of each version is the release notes that the update window
shows (MyGo reads `## [version]`), so write it for users, in Chinese and
English.

## [0.6.3] - 2027-01-03

- 没允许 Gocast 访问 iCloud 云盘时，可以在设置 › 同步里点「允许访问…」，Gocast 会重新打开，再弹出系统的授权窗口。
- 「同步」页的说明缩短了，只留用得上的。

- If Gocast isn’t allowed to access iCloud Drive, you can now click Allow Access… in Settings › Sync. Gocast relaunches, and the system asks for permission again.
- The text on the Sync page is shorter and keeps only what you need.

## [0.6.2] - 2027-01-02

- iCloud 同步有时会中途停下，设置里却说是没有权限。现在会写明是暂时读不到 iCloud 云盘，旁边可以直接点「重新打开 Gocast」。停下的原因还在查。

- iCloud sync could stop partway, and Settings said Gocast wasn’t allowed to access iCloud Drive. It now says that iCloud Drive can’t be read right now, with a Relaunch Gocast button next to it. We’re still looking into why it stops.

## [0.6.1] - 2027-01-02

- 设置窗口改了几处小地方：在列表里录快捷键时，滚动条不再压住开关；录快捷键时，只有你点的那一处会变；刚打开时，第一行不再像已经选中；深色时，编辑预设的框能看清边了。

- Small fixes in Settings. A scroll bar no longer covers the switches while you record a shortcut in the list, and only the place you clicked changes while recording. The first row no longer looks selected when you open the window. In dark mode, the preset editor now has a visible edge.

## [0.6.0] - 2027-01-01

- 设置窗口换了新样子。常用的三个快捷键放在最上面，点一下就能改；终端的出现位置和外观可以直接看图选。「关于」移到了左下角。原来的设置都还在。
- 快捷键、设置和终端预设也能用 iCloud 同步了，还在试用，默认关着。想用的话，在每台 Mac 的设置 › 同步里打开「快捷键和设置」。原来的「笔记」页并到了这里，已经打开的笔记同步不受影响。
- 预设里环境变量的值不会同步，每台 Mac 各填各的。命令会原样同步，密钥请不要写在命令里。
- 找不到预设的文件夹时，先不运行命令，让你选一个文件夹。以前会改在默认文件夹里运行。
- 修好一个终端闪退：程序输出的颜色很多、又带可点的链接时，悬浮终端可能突然停掉，正在跑的命令也跟着断。

- Settings has a new look. The three main shortcuts are at the top, where you can click one to change it, and you choose the terminal’s position and appearance from pictures. About is now in the bottom-left corner. All your settings are kept.
- Shortcuts, settings and terminal presets can now sync with iCloud too. This is a beta, and it’s off by default. To use it, turn on Shortcuts and settings in Settings › Sync on each Mac. The old Notes page is now part of Sync, and if note syncing is already on, it stays on.
- Values of environment variables in presets aren’t synced, so fill them in on each Mac. Commands are synced exactly as written, so don’t put keys or passwords in them.
- If a preset’s folder can’t be found, Gocast now asks you to choose one before running the command. It used to run in your default folder instead.
- Fixed a terminal crash. Output with many colors and a clickable link could stop the floating terminal, along with any commands running in it.

## [0.5.1] - 2027-01-01

- 笔记窗口左上角加了红色的关闭按钮，点一下就收起，写的字会先存好。按 Esc 或 ⌘W 也照样能收起。
- 同一篇笔记留了两份时，列表里的「另一份」会一直标着，直到你删掉其中一篇，或者两篇的标题不一样了。以前改一个字，标记就没了。

- The notes window now has a red close button in the top-left corner. Click it to hide the window; what you wrote is saved first. Esc and ⌘W still work too.
- When two copies of a note are kept, “Other copy” now stays in the list until you delete one or their titles differ. Before, changing a single character removed it.

## [0.5.0] - 2026-12-31

- 笔记可以用 iCloud 同步了，目前是试用，默认关着。想用的话，在每台 Mac 的设置 › 笔记里打开「用 iCloud 同步笔记（试用）」。笔记会放进你 iCloud 云盘的“Gocast”文件夹，在 iPhone 的“文件”里也能看到。
- 第一次打开同步时，Gocast 会先把现有的笔记另存一份，第一次同步全部完成后再留 30 天。
- 同一篇笔记在两边都改过时，两份都会留下。同步时被换掉的内容也会在这台 Mac 上留 30 天。
- 自动检查更新时，Mac 睡眠的时间现在也算进去，不会再因为合着盖子晚很多。

- Notes can now sync with iCloud. This is a beta, and it’s off by default. To use it, turn on Sync notes with iCloud (Beta) in Settings › Notes on each Mac. Your notes go in the “Gocast” folder in your iCloud Drive, so you can see them in Files on your iPhone too.
- The first time you turn on syncing, Gocast saves a copy of your notes first, and keeps it until 30 days after that first sync finishes.
- If a note was edited in two places, both copies are kept. Text replaced during syncing also stays on this Mac for 30 days.
- The daily check for updates now counts the time your Mac is asleep, so it no longer runs much later than it should.

## [0.4.2] - 2026-12-31

- 新增终端命令 gocast：在任何终端里记笔记、找笔记、开关保持唤醒，例如 `gocast note "买牛奶"`、`gocast awake 2h`，脚本和 AI 助手也能用。`gocast help` 列出所有命令。它不能删除或覆盖笔记，也读不到剪贴板历史。
- 想用这个命令，先到设置 › 通用，在「终端命令 gocast」右边点「安装」，系统可能会要你输入密码。以前用 Homebrew 装的 Gocast 也要点一次。
- 在别的应用里改了笔记文件，笔记窗口会马上显示新内容。两边都改过时，两份都会留下。
- 修好两处可能丢字的问题。以前磁盘满时删除刚改过的笔记，新写的字会丢，现在这篇会留下，并提示没能保存；以前笔记刚保存完就断电，那篇可能变成空的。

- New gocast terminal command: write and find notes and control Keep Awake from any terminal, like `gocast note "Buy milk"` or `gocast awake 2h`. Scripts and AI assistants can use it too. `gocast help` lists every command. It can’t delete or overwrite notes, and it can’t read your clipboard history.
- To use the command, go to Settings › General and click Install next to gocast Terminal Command. macOS may ask for your password. If you installed Gocast with Homebrew before this version, you need to do this once too.
- When you change a note’s file in another app, the notes window shows the change right away. If it was edited in both places, both copies are kept.
- Fixed two ways a note could lose text. If you deleted a note you had just edited while the disk was full, your latest changes were lost; now the note stays and Gocast tells you it couldn’t be saved. If the power went out right after a note was saved, the note could end up empty.

## [0.4.1] - 2026-12-28

- 保持唤醒会一直接着：退出 Gocast、更新或重启电脑后，下次打开 Gocast 时继续，直到你停止或到了定好的时间。想在重启电脑后自动接上，请在设置 › 通用里打开「登录时自动启动」。
- 保持唤醒开着时，Gocast 也会自动更新了，以前会一直等到它停下。
- 从旧版更新到这一版时，正开着的保持唤醒会停一次，更新后请再开一次。

- Keep Awake now carries on: after you quit Gocast, update it or restart your Mac, it resumes the next time Gocast opens, until you stop it or its time is up. To have it resume by itself after a restart, turn on Open Gocast at login in Settings › General.
- Gocast now updates automatically while Keep Awake is on. Before, it waited until Keep Awake ended.
- Updating to this version from an earlier one stops Keep Awake this once, so turn it on again afterwards.

## [0.4.0] - 2026-12-28

- 搜索面板打开更快一点，内存也少用一点。
- 底层换成了新版 MyGo，功能和样子跟 0.3.11 一样。

- The search panel opens a little faster, and Gocast uses a little less memory.
- Gocast now runs on a new version of MyGo, the framework it’s built with. Features and looks are the same as in 0.3.11.

## [0.3.11] - 2026-12-20

- 计算器认得更多简写：12u、12 USDT、12刀 都是 12 美元；1.5w 是 1.5 万，1kw 是 1 千万（如 1w usd、3.2W 日元 to cny）；货币前的 M、B 是百万、十亿（如 1M usd、2B usd 换人民币）。1m 还是 1 米。

- The calculator knows more shorthands: 12u, 12 USDT and 12刀 are 12 US dollars; w means ×10,000 (万) and kw ×10,000,000 (千万), as in 1w usd or 3.2W 日元 to cny; M and B before a currency mean million and billion, as in 1M usd or 2B usd in cny. 1m is still 1 metre.

## [0.3.10] - 2026-12-10

- 新版本下好后，Gocast 会在你一会儿没用电脑、它的窗口也都没开着时自己重新打开换上；之后第一次打开搜索面板会告诉你已更新到哪个版本。不想这样的话，在设置 › 通用里关掉「自动重新打开以更新」，就还是等你自己点“重新打开”。
- 浏览笔记（⌘P）里单击一行就打开，不用再双击；鼠标停在哪一行，哪一行浅浅地亮起来。
- 置顶的笔记在标题左边带个小图钉；列表不再分「已置顶」「最近」两段，置顶的照样排在最前面。
- 在浏览笔记里右键一行，可以置顶 / 取消置顶、拷贝为 Markdown、删除笔记，作用在右键的那一篇。
- 笔记顶栏右边多了「⋯」按钮，点开就是 ⌘K 的操作菜单。
- 浏览笔记、操作菜单和点开的目录开着时，点它外面只会把它关上，不会顺手在笔记里放下光标、选中文字或拖动窗口；切到别的 App 或窗口时也会关上。
- 在浏览笔记里按 ⇧⌘C 拷贝选中的那篇，在操作菜单里按 ⇧⌘C 拷贝正在看的那篇（以前什么也没拷）。
- 删除笔记只用 ⌃X：浏览笔记里 ⌘⌫ 不再删除笔记。
- 删掉正在看的笔记后，换成列表里它下面那一篇（它是最后一篇就换成上面那篇），不再跳到最近的第一篇。

- When a new version is ready, Gocast now relaunches to switch to it while you’re away and none of its windows is open, and the next time you open the search panel it tells you the version it updated to. To relaunch when you choose instead, turn off Relaunch automatically to update in Settings › General.
- In Browse Notes (⌘P), one click opens a note instead of two, and the row under the pointer lights up.
- Pinned notes show a small pin before their title. The list no longer splits into Pinned and Recent; pinned notes still come first.
- Right-click a note in Browse Notes to pin or unpin it, copy it as Markdown, or delete it.
- The notes window’s top bar has a new ⋯ button that opens the actions menu (⌘K).
- With Browse Notes, the actions menu or the contents (opened by a click) open, clicking outside only closes them; it no longer puts the caret in the note, selects text or moves the window. Switching to another app or window closes them too.
- ⇧⌘C in Browse Notes copies the chosen note, and in the actions menu the note you’re viewing (it copied nothing before).
- Deleting a note is ⌃X only: ⌘⌫ in Browse Notes no longer deletes.
- Deleting the note you’re viewing now shows the one below it in the list (or the one above, if it was last) instead of the newest note.

## [0.3.9] - 2026-12-10

- 悬浮终端也可以跑在 herdr 里：在设置 › 悬浮终端 › 终端运行在里选 herdr，标签和分屏放进 herdr 里一个叫“Gocast”的地方，在任何终端里打开 herdr 都能接着用。Gocast 会自己在后台起 herdr，不用另外打开。
- 跑在 herdr 里时暂时还不行的：程序自己往剪贴板拷贝（用鼠标选中拷贝照常）、在旧输出里查找、命令出错时显示退出码。
- 设置里「终端运行在」的三个选项都带上了各自的图标，跑在 herdr 里的标签右下角也有 herdr 标记。

- The floating terminal can also run in herdr: choose herdr under Settings › Floating Terminal › Run Terminals In, and tabs and panes live in a “Gocast” space in herdr, so you can pick them up from herdr in any terminal. Gocast starts herdr in the background for you.
- Not yet supported in herdr: programs copying to the clipboard themselves (selecting with the mouse works), finding in past output, and showing exit codes when a command fails.
- The three choices under Run Terminals In now show their icons, and tabs running in herdr get a herdr badge in the corner.

## [0.3.8] - 2026-12-10

- 笔记换了新的编辑器，还是边写边排版：光标在哪一行，那一行才露出 `**`、`#` 这类符号，其他地方显示排好的样子。
- 代码块里按 Shift+回车，不会再把代码块断成两截。
- 从别处粘贴进来的文字照原样保留：每一行还是一行，不会被整段当成代码块。
- 笔记文件按你写的原文保存，编辑器不会改写你的 Markdown。

- Notes have a new editor that still formats as you type: the line with the cursor shows marks like `**` and `#`, and the rest stays formatted.
- Shift+Return inside a code block no longer splits it in two.
- Pasted text stays as it was: each line stays a line, and it’s no longer turned into a code block.
- Notes are saved exactly as you wrote them; the editor never rewrites your Markdown.

## [0.3.7] - 2026-12-06

- 终端运行在 Rex 时更稳了：连不上会写出原因（比如没找到正在运行的 Rex、Rex 太久没回应），并且每隔几秒自己重连，Rex 重启或更新后标签自己回来，出「已重新连上 Rex」。下面有「拷贝诊断信息」，一键拷出版本和出错那一步，方便反馈。在设置里选 Rex 时会先试连一次，连不上就在那一行写原因。
- 悬浮终端里按 ⌘, 直接打开设置的「悬浮终端」页。
- 悬浮终端的标签可以改名：双击标签的名字，或者右键选「重命名标签」，直接在标签上改，按 ↵ 确定、Esc 取消。改过的名字不会被自动标题盖掉，Gocast 重启后还在；名字清空就回到自动标题。在 Rex 里运行的标签，名字和 Rex 里的窗口名互相同步。

- Running terminals in Rex is sturdier: when Gocast can't reach Rex it says why (no running Rex found, Rex took too long to respond, and so on) and reconnects by itself every few seconds, so tabs come back after Rex restarts or updates, with a “Reconnected to Rex” note. Copy Diagnostics copies the versions and the failing step for a bug report. Choosing Rex in Settings tries the connection first and shows the reason in that row if it fails.
- ⌘, in the floating terminal opens Settings on the Floating Terminal page.
- Floating-terminal tabs can be renamed: double-click a tab's name, or right-click it and choose Rename Tab, and type on the tab itself; ↵ keeps the name, Esc cancels. A name you give stays put over the automatic title and survives restarting Gocast; clear it to get the automatic title back. For tabs running in Rex, the name and the Rex window's name stay in sync both ways.

## [0.3.6] - 2026-12-06

- 笔记有了目录：有两个以上标题时，右上角出几根短横线，一根一个标题，正在看的那段颜色深一些。鼠标停上去展开成标题列表，点一个就滚到那里，标题闪一下。
- 悬浮终端可以在 Rex 里运行：在设置 › 悬浮终端 › 终端运行在 里选 Rex，之后新开的标签和分屏放在 Rex 里一个叫“Gocast”的地方，在 Rex App 和 iPhone 上也能接着用；开着的标签照旧，在 Rex 里运行的标签右下角有个 Rex 标记。需要 macOS 15 或更新的系统，并且装好 Rex 才有这一项；默认不开，终端照旧在 Gocast 里运行。

- Notes have contents: with two headings or more, short dashes at the top right show them, one each, the section you're reading darker. Rest the pointer on them for a list of the headings; click one to scroll there, and it flashes.
- The floating terminal can run in Rex: choose Rex under Settings › Floating Terminal › Run Terminals In. New tabs and panes then live in a “Gocast” space in Rex, so you can pick them up in the Rex app and on iPhone; open tabs stay as they are, and a Rex badge at the bottom right marks the tabs running there. Needs macOS 15 or later with Rex installed; it’s off by default, and terminals keep running in Gocast.

## [0.3.5] - 2026-12-06

- 从网页、备忘录、Notion、Word 等地方粘贴到笔记时保留格式：标题、粗体、斜体、删除线、代码、引用、列表、链接和分割线都留下，字体、颜色和图片去掉，表格每行变成一行文字。复制来的 Markdown 文字也会变成对应的格式。想只贴文字就按 ⌘⇧V；按一次 ⌘Z 撤掉整次粘贴。
- 笔记的行距放宽了：正文约 1.67 倍行高，段落、标题、列表、引用、代码块和分割线之间也空得更开，中文长段落读起来不挤。
- 修好：在代码块里（或刚打完 `` ``` `` 时）粘贴，代码块会消失。现在粘贴的内容原样进代码块，缩进、空行都在；内容里带 `` ``` `` 也不会把代码块截断。
- 笔记里的代码块：鼠标停上去右上角出一个拷贝按钮，点一下只拷贝代码本身。

- Pasting into a note from a web page, Notes, Notion, Word and the like keeps its formatting: headings, bold, italic, strikethrough, code, quotes, lists, links and rules stay; fonts, colors and pictures go, and each table row becomes a line of text. Markdown copied as text turns into the same formatting. Press ⌘⇧V to paste just the text; one ⌘Z undoes the whole paste.
- Notes have roomier spacing: body text on about 1.67× line height, and more room between paragraphs, headings, list items, quotes, code blocks and rules, so long Chinese paragraphs read easily.
- Fixed: pasting into a code block (or right after typing `` ``` ``) made the block disappear. The text now goes into the block as it is, indents and blank lines kept; a `` ``` `` in it no longer cuts the block short.
- Code blocks in notes: hover one and a copy button appears at its top right; one click copies just the code.

## [0.3.4] - 2026-12-06

- 搜索面板里选中应用，⌘K 选「卸载…」即可卸载。装了 [Mole](https://github.com/tw93/Mole) 就在悬浮终端新标签里交给 Mole；没装就确认后移到废纸篓，可以放回原处。系统和苹果的应用没有这一项。
- 刚装好或刚更新的应用不再一直没有图标：下次唤出面板就补上，应用更新换了图标也会跟着换。
- 在悬浮终端里按 ⌘W 只关当前标签，不再把整个终端收起；想收起就连按两次 ⌘W，其余标签和里面的程序照常跑。按住 ⌘ 的提示里也写上了。
- 悬浮终端可以分屏了：⌘D 向右分、⌘⇧D 向下分，每块是一个独立的终端。点一下或按 ⌘⌥ 方向键切换，拖中间的线调大小，双击线回到一半一半；⌘W 先关当前这块。分屏和比例在 Gocast 重开后都还在。
- 修好了一个少见的问题：悬浮终端的后台刚启动时，偶尔会马上退出，或者还在跑却再也连不上，终端只好在 Gocast 里跑，Gocast 重开后也找不回来。

- Select an app in the search panel, press ⌘K and choose Uninstall…. With [Mole](https://github.com/tw93/Mole) installed, Mole does it in a new floating-terminal tab; without it, the app goes to the Trash once you confirm, and you can put it back. System and Apple apps don’t have this action.
- Apps that were just installed or updated no longer stay without an icon: it shows the next time you open the panel, and an app that changes its icon in an update shows the new one.
- In the floating terminal, ⌘W closes just the current tab instead of hiding the whole terminal. Press ⌘W twice quickly to hide it; the other tabs and their programs keep running. The hints shown while you hold ⌘ say so too.
- Split the floating terminal into panes, each its own terminal: ⌘D splits right, ⌘⇧D splits down. Click a pane or press ⌘⌥ and an arrow key to switch, drag the line between panes to resize them, and double-click it to share the room evenly again; ⌘W closes the current pane first. Panes and their sizes come back when Gocast restarts.
- Fixed a rare problem where the floating terminal’s background process, just after it started, quit at once or kept running but could no longer be reached, so terminals ran in Gocast instead and didn’t come back after Gocast restarted.

## [0.3.3] - 2026-11-25

- 终端外观选 Ghostty 时，悬浮终端会跟着你自己的 Ghostty 配置走：主题、字体、字号、配色、光标、留白和透明度都一样。在 Ghostty 里改了配置，下次唤出终端就换上。没有配置或读不了时，还是 Ghostty 默认的样子。
- 字号在 Gocast 里没调过的话，用 Ghostty 配置里的字号；在设置里调过就以 Gocast 为准。
- 按住悬浮终端顶部的标签栏可以把它拖到别处，这次用完收起后，下次还是从「出现位置」出来。

- With Appearance set to Ghostty, the floating terminal follows your own Ghostty config: theme, font, size, colors, cursor, padding and opacity. Change it in Ghostty and the terminal picks it up the next time you summon it. With no config, or one that can’t be read, it keeps Ghostty’s default look.
- If you haven’t changed the font size in Gocast, the size from your Ghostty config is used; once you change it in Settings, Gocast’s wins.
- Drag the floating terminal by its tab bar to move it out of the way. After you put it away, it comes back at its usual position next time.

## [0.3.2] - 2026-11-25

- 悬浮终端默认换成 Ghostty 的样子：深灰底、JetBrains Mono 字体、Ghostty 的配色和白色方块光标，浅色深色外观下都一样。Powerlevel10k 这类提示符里的图标也能正常显示，字体随 Gocast 自带，不用另装。
- 想要原来的磨砂玻璃样子，在设置 › 悬浮终端 › 终端外观里选 Gocast，开着的终端立刻换，内容不丢。

- The floating terminal now looks like Ghostty out of the box: dark gray background, JetBrains Mono, Ghostty’s colors and a white block cursor, the same in light and dark appearance. Icons in prompts like Powerlevel10k show properly; the fonts come with Gocast, nothing to install.
- Prefer the old frosted glass? Choose Gocast under Settings › Floating Terminal › Appearance. Open terminals switch at once and keep their content.

## [0.3.1] - 2026-11-24

- 打开搜索面板时不再分「推荐」「Gocast」两段，合成一列：常用的在前，Gocast 自己的功能接在后面，同一项只出现一次。
- Gocast 自己的功能右边只写「Gocast」，快捷键只在选中那一行出现，打字搜到它们时也一样。

- The search panel no longer splits into Suggestions and Gocast when it opens. It’s one list: what you use most comes first, Gocast’s own items follow, and nothing appears twice.
- Gocast’s own items are marked just “Gocast”, and their shortcut shows only on the selected row, including when you find them by typing.

## [0.3.0] - 2026-11-23

- 新增保持唤醒：在搜索里打「唤醒」就能让 Mac 不睡眠，也能直接打时长或时间，比如「唤醒 1h」「到 17:30」。开着时菜单栏图标变成实心的，菜单里能看到还剩多久、随时停止。退出 Gocast 就自动结束。
- 设置 › 通用里可以打开「保持唤醒时允许屏幕关闭」：屏幕照常关，Mac 不睡眠，下载和终端里的命令接着跑。
- 原来的「快捷键」页改叫「搜索与快捷键」：所有功能和应用按组列出，每一项都能设快捷键，也能用右边的开关从搜索里藏起来，藏起来的快捷键照样能用。整组也能一键关，顶上能筛出「已隐藏」的找回来。
- 在搜索面板里按 ⌘K，最后一项「在搜索中隐藏」能直接把用不上的那一项藏掉。
- 设置窗口换了新样子，按住顶部或侧边栏空白处就能拖动；「出现位置」的小图点一下或停在上面，会演示终端从哪儿出来。
- 修好了在设置里切换页面时，「出现位置」那块会跳一下的问题。

- New: Keep Awake. Type “awake” in search to stop your Mac from sleeping, or type a length or a time, like “awake 1h” or “until 17:30”. While it’s on, the menu bar icon is filled in, and its menu shows how long is left and lets you stop. Quitting Gocast ends it.
- Turn on “Let the screen turn off while keeping awake” in Settings › General: the screen turns off as usual, but your Mac stays awake, so downloads and terminal commands keep going.
- The Shortcuts page is now Search & Shortcuts: everything Gocast can open is listed in groups, and each item can have a shortcut or be hidden from search with the switch on the right. Hidden items still work with their shortcuts. You can turn off a whole group, and the Hidden filter at the top brings things back.
- Press ⌘K in the search panel and choose Hide from Search to hide the item you don’t need.
- Settings has a new look, and you can drag the window by its top or the empty part of the sidebar. Click or hover over a Position picture to see where the terminal comes from.
- Fixed the Position section jumping when you switched pages in Settings.

## [0.2.1] - 2026-11-20

- 修好了更新后点「重新打开」，Gocast 有时没再出现的问题。现在新版在 Gocast 退出的那一刻才换上，下载好以后后台不再挂着任何东西。每一步都记在 `~/Library/Logs/Gocast/update.log`。
- 修好了 Gocast 刚启动时又被打开一次（比如更新重新打开时正好点了图标）会直接退出的问题。现在会等准备好，再打开搜索面板。
- 从 0.2.0 或更早的版本升到 0.2.1，这一次还是由旧版负责重新打开。万一没自动出现，手动打开 Gocast 就是新版；之后的更新不会再这样。

- Fixed Gocast sometimes not coming back after you chose Relaunch to finish an update. The new version is now swapped in the moment Gocast quits, and nothing is left waiting in the background after the download. Each step is logged in `~/Library/Logs/Gocast/update.log`.
- Fixed Gocast quitting when it was opened again while still starting up (for example, clicking its icon as an update relaunched it). It now opens the search panel once it’s ready.
- Updating from 0.2.0 or earlier to 0.2.1, the old version still handles the relaunch this one time. If Gocast doesn’t come back on its own, open it and you’ll have the new version. Later updates won’t do this.

## [0.2.0] - 2026-11-19

- 设置 › 悬浮终端的「出现位置」改成一排六张小图：顶部、中央、底部、左侧、右侧、鼠标处，每张都画出终端会在哪儿，点哪张选哪张。
- 「鼠标旁边」改成「鼠标处」：唤出悬浮终端时，终端里正在输入的那一行对准鼠标。跑 agent 时就是底下的输入框，眼睛不用找。放不下时贴着屏幕边，不会出屏。

- Position in Settings › Floating Terminal is now a row of six pictures: Top, Center, Bottom, Left, Right and At Pointer. Each one shows where the terminal goes; click the one you want.
- Near Pointer is now At Pointer: when the floating terminal appears, the line you’re typing on lines up with the pointer. With an agent running, that’s its input box at the bottom, right where you’re looking. If there’s no room, it stays inside the screen.

## [0.1.9] - 2026-11-19

- 悬浮终端可以选在哪儿出现：顶部居中（和以前一样）、屏幕中央、底部居中、左侧、右侧，或者鼠标旁边。在设置 › 悬浮终端的「出现位置」里选。
- 选「鼠标旁边」时，终端出现在鼠标下方，下面放不下就到上方。
- 「出现位置」旁边有一个小屏幕示意图，换选项时能看到终端会摆在哪儿。
- 修好了笔记往下滚时，文字会压到窗口顶栏上的问题。

- Choose where the floating terminal appears: top center (as before), center, bottom center, left, right, or near the pointer. Find it under Position in Settings › Floating Terminal.
- Near Pointer opens the terminal just below the pointer, or above it if there’s no room.
- A small picture of your screen next to Position shows where the terminal will go as you change it.
- Fixed text in a note showing over the window’s top bar when you scroll.

## [0.1.8] - 2026-11-17

- 新增笔记：在搜索里选「笔记」，会浮出一个笔记窗口，随手就能记。第一行就是标题，一次看一篇。
- 写 Markdown 边写边排版：标题、粗体、列表、待办、引用、代码、链接都直接显示成排好的样子，⌘B、⌘I、⇧⌘9 这些快捷键和 Raycast 一样。
- 按 ⌘P 浏览和搜索所有笔记，标题和正文都能搜到。常看的按 ⇧⌘P 置顶，再用 ⌘1 到 ⌘9 直接打开。
- 停笔就自动保存，每篇一个 Markdown 文件，只存在这台 Mac 上。删掉的笔记进废纸篓，能找回来。
- 「笔记」「新建笔记」「搜索笔记」都能在设置 › 快捷键里设快捷键。

- New: Notes. Choose Notes in search and a notes window floats up, ready to write in. The first line is the title, and you see one note at a time.
- Markdown formats as you type: headings, bold, lists, to-dos, quotes, code and links show up formatted right away, and shortcuts like ⌘B, ⌘I and ⇧⌘9 match Raycast.
- Press ⌘P to browse and search all your notes by title or text. Pin the ones you use with ⇧⌘P, then open them with ⌘1 to ⌘9.
- Notes save as soon as you stop typing, one Markdown file each, and stay on this Mac. Deleted notes go to the Trash, so you can get them back.
- Notes, New Note and Search Notes can each have a shortcut in Settings › Shortcuts.

## [0.1.7] - 2026-11-16

- 悬浮终端不再跟着 Gocast 停：退出、崩溃或更新以后，终端里正在跑的命令接着跑，标签和输出都还在。想全部停掉，在菜单栏点「结束所有终端」。
- 在悬浮终端里按住 ⌘，会浮出终端里能用的快捷键，标签上也标出 1 到 9。
- 搜索里能直接做系统操作：锁定屏幕、睡眠、关闭显示器、调音量、切换深浅色、清倒废纸篓、推出磁盘等 24 条。重新启动、关机这类会先问一句。
- 也能摆窗口：左右半屏、四分之一、三分之一、最大化、居中、移到另一块屏幕等 22 条。第一次用要在“辅助功能”里打开 Gocast。
- 这些都能在设置 › 快捷键的「系统与窗口」里设快捷键。

- The floating terminal no longer stops with Gocast: after a quit, crash or update, running commands keep going, and your tabs and output are still there. To stop them all, choose Close All Terminals from the menu bar.
- Hold ⌘ in the floating terminal to see its shortcuts, with tabs numbered 1 to 9.
- Run system actions from search: lock the screen, sleep, sleep displays, change the volume, switch between light and dark, empty the Trash, eject disks and more, 24 in all. Restart, Shut Down and the like ask first.
- Arrange windows too: halves, quarters, thirds, maximize, center, move to another display and more, 22 in all. The first time, turn on Gocast in Accessibility.
- Give any of them a shortcut under System & Window in Settings › Shortcuts.

## [0.1.6] - 2026-11-13

- 预设的命令结束后（包括按 ⌃C），这个标签直接变回普通终端，停在预设的文件夹里，可以接着敲。正常结束不留字，出错才留一行灰字。
- 可以给悬浮终端设一个默认文件夹，新开的终端从这里开始；没填文件夹的预设也用它。
- 设置里有了单独的「悬浮终端」页：默认文件夹、字号、大小这些终端设置和预设都在这里，通用页更清爽了。
- 搜索结果里应用图标下面不再有表示正在运行的小点。

- When a preset’s command ends, including with ⌃C, the tab turns into a plain terminal in the preset’s folder, so you can keep typing. Nothing is printed when it ends normally; a grey line appears only if it fails.
- Set a default folder for the floating terminal: new terminals start there, and so do presets without a folder.
- The floating terminal has its own page in Settings, with the default folder, font size, size and presets together. General is shorter.
- App icons in search results no longer have a dot showing they are running.

## [0.1.5] - 2026-11-13

修好了剪贴板历史里看图时会先撑到原尺寸再缩回去的问题，现在一选中就是原本该有的大小。
Fixed an image in clipboard history briefly appearing at full size before shrinking: it now opens at its final size.

## [0.1.4] - 2026-11-13

剪贴板历史里，截图软件拷来的图片现在能直接看到了：列表里是缩略图，右边显示整张图，下面多一行尺寸。这类条目仍算「文件」，粘贴出去还是文件。图是从原文件读的，没有另存一份，原文件删掉或挪走后就看不到了。
Images you copy as files, the way screenshot apps do it, now show up in clipboard history: a thumbnail in the list, the whole picture on the right, and its dimensions underneath. They still count as files. The picture is read from the original file and not stored separately, so it’s gone once that file is moved or deleted.

## [0.1.3] - 2026-11-13

更新不再弹窗口了。Gocast 会在后台把新版本下好，只在搜索面板左下角、⌘K 里和菜单栏轻轻提示一句「重新打开」；点了几秒内换上，不点也没关系，下次退出或重启 Mac 就是新版。关于页的「检查更新」也直接在那里显示结果。
Updates no longer ask first. Gocast downloads the new version in the background and only mentions it in the search panel, ⌘K and the menu bar: relaunch when you like, or it switches over the next time Gocast quits. Check for Updates in About shows its result right there.

## [0.1.2] - 2026-11-13

小更新，功能和你的数据都不变。App 里附带的第三方许可说明更新到了现在用的版本。
A small update; features and your data stay the same. The third-party licenses that come with the app are now up to date.

## [0.1.1] - 2026-11-13

小更新，没有新功能。这一版主要用来确认自动更新顺利：更新后你的设置、预设、快捷键和剪贴板历史都会原样保留。
A small update with no new features. It makes sure updating goes smoothly: your settings, presets, shortcuts and clipboard history stay as they were.

## [0.1.0] - 2026-11-13

第一个版本。First release.

### 新增 Added

- 搜索面板：⌘Space 唤出（被聚焦搜索占用时先用 ⌥⇧Space），按中文名、英文名或拼音找应用和终端预设，↵ 打开，⌘K 看更多操作。打开时先列出常用的应用和预设；想要只有搜索框，在设置 › 通用里打开「打开时只显示搜索框」。
  Search panel: ⌘Space (⌥⇧Space while Spotlight has it) finds apps and terminal presets by their Chinese or English name or by pinyin; ↵ opens, ⌘K shows more actions. It opens with your most-used apps and presets; turn on Show only the search field in Settings › General for just the search field.
- 应用和预设的快捷键：给任意应用或终端预设设一个快捷键，在哪儿按都行。没开就打开，在后面就叫到前面，已在最前面再按一下就隐藏；预设在悬浮终端里打开。在设置 › 快捷键的列表里搜到它直接设，或在搜索面板里选中后按 ⌘K。
  App and preset shortcuts: give any app or terminal preset its own shortcut that works from anywhere. It opens the app, brings it to the front, or hides it if it's already in front; a preset opens in the floating terminal. Set one from the list in Settings › Shortcuts, or select it in the search panel and press ⌘K.
- 计算器：在搜索框里直接打算式、单位或汇率（如 `100 美元换日元`），最上面出答案，↵ 拷走。汇率每天联网取一次，断网用上次的；设置里可关掉「在搜索中计算」。
  Calculator: type math, units or currencies in the search panel (like `100 usd in jpy`) and the answer shows up on top; ↵ copies it. Exchange rates are fetched once a day and work offline; turn it off in Settings › General (Calculate in search).
- 悬浮终端：⌃\` 从屏幕上方落下，多个标签，预设在指定文件夹里直接运行命令。
  Floating terminal: ⌃\` drops it from the top of the screen, with tabs; presets run a command in a folder.
- 剪贴板历史：⌃⌘V 唤出（也可在搜索面板里找「剪贴板历史」），记下拷贝过的文字、链接、图片和文件，只存在这台 Mac 上；↵ 直接粘贴到刚才的应用，可置顶、按类型筛选，设置里可关掉、改保留时长、排除应用。
  Clipboard history: ⌃⌘V (or Clipboard History in the search panel) keeps the text, links, images and files you copy, only on this Mac; ↵ pastes into the app you were in; pin items, filter by type, and turn it off, set how long items are kept or exclude apps in Settings › Clipboard.
- 设置：快捷键（Gocast 自己的和每个应用、预设的）、终端预设、剪贴板、通用（登录时自动启动、打开时只显示搜索框、在搜索中计算、自动检查更新、终端字号和大小、失焦时收起）、关于。
  Settings: shortcuts (Gocast's own, and one per app or preset), terminal presets, clipboard, General (open at login, show only the search field, calculate in search, check for updates automatically, terminal font size and size, hide on click away) and About.
- 菜单栏图标和菜单，含「检查更新…」。
  Menu bar icon and menu, with Check for Updates….
- 简体中文和英文界面，深色和浅色外观。
  Simplified Chinese and English, light and dark appearance.
