terraform {
  required_providers {
    greeting = {
      source  = "polybridge.local/polybridge/greeting"
      version = "0.1.0"
    }
  }
}

data "greeting_hello" "example" {
  name = "PolyBridge"
}

variable "content" {
  type    = string
  default = "Hello from TypeScript\n"
}

resource "greeting_file" "note" {
  path    = "${path.cwd}/note.txt"
  content = var.content
}

output "message" {
  value = data.greeting_hello.example.message
}
