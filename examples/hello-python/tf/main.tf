terraform {
  required_providers {
    hello = {
      source = "polybridge/hello"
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

provider "hello" {
  root = var.root
}

resource "hello_file" "greeting" {
  path    = var.file_name
  content = var.content
  tags = {
    env   = "dev"
    owner = "polybridge"
  }
}

data "hello_file" "read_back" {
  path       = hello_file.greeting.path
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
