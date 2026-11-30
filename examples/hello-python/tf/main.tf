terraform {
  required_providers {
    hello = {
      source  = "polybridge.local/polybridge/hello" # installed by `polybridge add` or `polybridge sync`
      version = "0.1.0"
    }
  }
}

variable "root" {
  type        = string
  description = "Directory the provider writes files into."
}

variable "file_name" {
  type    = string
  default = "greeting.txt"
}

variable "content" {
  type    = string
  default = "hello from python\n"
}

variable "extras" {
  type = list(object({ name = string, content = string }))
  default = [
    { name = "notes.txt", content = "first note" },
  ]
}

variable "acl" {
  type = set(object({ user = string, access = string }))
  default = [
    { user = "alice", access = "rw" },
    { user = "bob", access = "r" },
  ]
}

variable "mode" {
  type    = string
  default = null
}

variable "executable" {
  type    = bool
  default = null
}

variable "encoding" {
  type    = string
  default = null
}

variable "tags" {
  type = map(string)
  default = {
    env   = "dev"
    owner = "polybridge"
  }
}

variable "owner" {
  type    = string
  default = "platform-team"
}

variable "read_timeout" {
  type    = string
  default = null
}

variable "mkdirs" {
  type    = bool
  default = null
}

provider "hello" {
  root   = var.root
  mkdirs = var.mkdirs
}

resource "hello_file" "greeting" {
  path    = var.file_name
  content = var.content
  tags    = var.tags

  metadata = {
    owner  = var.owner
    labels = { tier = "demo" }
  }
  extra_files = var.extras
  acl         = var.acl
  mode        = var.mode
  executable  = var.executable
  encoding    = var.encoding

  timeouts {
    read = var.read_timeout
  }
}

data "hello_file" "read_back" {
  path       = hello_file.greeting.path
  encoding   = hello_file.greeting.encoding
  depends_on = [hello_file.greeting]
}

output "id" {
  value = hello_file.greeting.id
}

output "sha256" {
  value = hello_file.greeting.sha256
}

output "size" {
  value = hello_file.greeting.size
}

output "read_back" {
  value = data.hello_file.read_back.content
}

output "extra_ids" {
  value = hello_file.greeting.extra_files == null ? "" : join(",", [for e in hello_file.greeting.extra_files : e.id])
}

output "extra_shas" {
  value = hello_file.greeting.extra_files == null ? "" : join(",", [for e in hello_file.greeting.extra_files : e.sha256])
}

output "written_at" {
  value = try(hello_file.greeting.metadata.written_at, "")
}

output "encoding" {
  value = hello_file.greeting.encoding
}
