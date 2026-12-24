package com.muses.player.core.webdav

import java.io.File

/** WebDAV 认证失败异常 */
class WebDavAuthException(message: String) : Exception(message)

/** WebDAV 请求失败异常 */
class WebDavRequestException(val code: Int, message: String) : Exception(message)
