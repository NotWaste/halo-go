# halo-go

[Halo 1.6](https://github.com/halo-dev/halo/tree/release-1.6) 博客的轻量 Go 重写版：**同一个数据库**、**默认 anatole 主题**、
**原版 halo-admin 1.6 后台**，内存占用约 20–30 MB（Halo 1.x 的 JVM 需要 700 MB 以上），1 核 1G 的小机器也能稳定运行。

[English](README.md)

## 为什么

Halo 1.x 用着顺手，但 Spring Boot 对小服务器太重。halo-go 保留个人博客真正用到的功能——文章、页面、分类、标签、
附件、菜单、友链、订阅和后台——用 Go 重新实现，编译成一个静态二进制文件。

| | Halo 1.6（JVM） | halo-go |
|---|---|---|
| 常驻内存 | 700–800 MB | 20–30 MB |
| Docker 镜像 | 约 300 MB | 约 60 MB（distroless，非 root） |
| 数据库 | MySQL / MariaDB / H2 | MySQL / MariaDB（同一表结构，无需迁移） |

## 功能

- 前台：首页、文章、独立页面（`/s/{slug}`）、归档、分类、标签、友链、图库、搜索、RSS/Atom、sitemap（XML/HTML）、
  robots.txt、私密文章/分类，使用 anatole 主题渲染。
- 后台：原版 halo-admin 1.6.1，地址 `/admin`。支持写作发布、草稿与历史版本、页面、分类、标签、附件（本地存储，含缩略图）、
  菜单、友链、博客设置、主题设置、个人资料和密码。
- 数据兼容：读写方式与 Halo 1.6 一致（包括 `content_patch_logs` 版本链），可以在 Halo 和 halo-go 之间双向切换。
- 默认安全加固：只读数据库模式、后台域名隔离、后台 CSP、按客户端限流、签名解锁 Cookie、非 root 的 distroless 镜像。

不包含：评论、日志、图库管理、主题商店/在线编辑、备份迁移、插件、两步验证、对象存储上传（已有的远程附件仍可正常显示）。

## 快速开始（Docker）

```bash
git clone https://github.com/NotWaste/halo-go.git && cd halo-go
cp .env.example .env            # 填写 HALO_DB_*、HALO_SECRET（openssl rand -hex 32）
# 工作目录（HALO_DATA，默认 /root/.halo）需要允许 uid 65532 进入，upload/ 需要可写，
# 见 docs/deployment.md 第 2 节
docker compose up -d --build    # 监听 127.0.0.1:8090，前面放一个带 TLS 的反向代理
```

数据库也想放在同一台 VPS 上？把 Halo 的数据库导出文件放进 `initdb/`，执行
`docker compose -f compose.yaml -f compose.mariadb.yaml up -d --build`（MariaDB 10.11，首次启动自动导入）。
进程守护和开机自启由 Docker 的重启策略负责，不需要 systemd。

然后访问 `https://你的域名/` 和 `https://你的域名/admin`（或你设置的 `HALO_ADMIN_HOST`），用原来的 Halo 账号登录。
halo-go 需要一个已有的 Halo 1.x 数据库，不提供安装向导。

反向代理、升级和备份见 [docs/deployment.md](docs/deployment.md)；正在运行的 Halo 站点如何切换见
[docs/migrate-from-halo-1.6.md](docs/migrate-from-halo-1.6.md)。

## 配置

所有配置来自环境变量（`HALO_*`）或可选的 `config.toml`，见 [config.example.toml](config.example.toml) 和
[.env.example](.env.example)。各项含义见英文 README 的配置表。

## 从源码构建

```bash
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/halo ./cmd/halo
docker build -t halo-go .
```

需要 Go 1.26.11 或更高版本。

## 安全

发现漏洞请私下报告，见 [SECURITY.md](SECURITY.md)。

## 许可证

halo-go 以 [GPL-3.0](LICENSE) 发布。项目内置了编译好的 halo-admin 后台（GPL-3.0）和 Halo 项目的 anatole 主题，
第三方组件与署名见 [NOTICE](NOTICE)。halo-go 是独立项目，与 Halo 官方团队无关，也未获其背书。
