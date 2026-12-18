//! Process entrypoint. The evaluator stays in the library; this file only
//! checks invariants and, unless `--self-check` is set, serves health routes.
#![forbid(unsafe_code)]

use std::env;
use std::io::{Read, Write};
use std::net::{TcpListener, TcpStream};
use std::time::Duration;

fn main() {
    if let Err(err) = suturehook_policy_engine::self_check() {
        eprintln!("self-check failed: {err}");
        std::process::exit(1);
    }

    if env::args().skip(1).any(|arg| arg == "--self-check") {
        println!("self-check ok");
        return;
    }

    let raw = env::var("POLICY_ENGINE_PORT").unwrap_or_else(|_| "8090".to_string());
    let port: u16 = match raw.parse() {
        Ok(port) if port != 0 => port,
        _ => {
            eprintln!("POLICY_ENGINE_PORT is invalid");
            std::process::exit(1);
        }
    };

    if let Err(err) = serve(port) {
        eprintln!("server: {err}");
        std::process::exit(1);
    }
}

fn serve(port: u16) -> std::io::Result<()> {
    let listener = TcpListener::bind(("0.0.0.0", port))?;
    eprintln!("policy-engine listening on {port}");
    for conn in listener.incoming() {
        match conn {
            Ok(stream) => {
                if let Err(err) = handle(stream) {
                    eprintln!("client: {err}");
                }
            }
            Err(err) => eprintln!("accept: {err}"),
        }
    }
    Ok(())
}

fn handle(mut stream: TcpStream) -> std::io::Result<()> {
    stream.set_read_timeout(Some(Duration::from_secs(2)))?;
    stream.set_write_timeout(Some(Duration::from_secs(2)))?;

    let mut buf = [0u8; 4096];
    let n = match stream.read(&mut buf) {
        Ok(0) => return Ok(()),
        Ok(n) => n,
        Err(err) => return Err(err),
    };
    let text = String::from_utf8_lossy(&buf[..n]);
    let line = text.lines().next().unwrap_or("");
    let mut parts = line.split_whitespace();
    let method = parts.next().unwrap_or("");
    let raw_path = parts.next().unwrap_or("");
    let path = raw_path.split('?').next().unwrap_or("");

    if method.is_empty() || path.is_empty() {
        return write_json(&mut stream, 400, true, r#"{"error":"bad_request"}"#);
    }
    if method != "GET" && method != "HEAD" {
        return write_json(
            &mut stream,
            405,
            method != "HEAD",
            r#"{"error":"method_not_allowed"}"#,
        );
    }

    let (status, body) = match path {
        "/healthz" => (200, r#"{"status":"ok"}"#),
        "/readyz" => (200, r#"{"status":"ready"}"#),
        _ => (404, r#"{"error":"not_found"}"#),
    };
    write_json(&mut stream, status, method != "HEAD", body)
}

fn write_json(
    stream: &mut TcpStream,
    status: u16,
    include_body: bool,
    body: &str,
) -> std::io::Result<()> {
    let reason = match status {
        200 => "OK",
        400 => "Bad Request",
        404 => "Not Found",
        405 => "Method Not Allowed",
        _ => "Error",
    };
    let headers = format!(
        "HTTP/1.1 {status} {reason}\r\nContent-Type: application/json; charset=utf-8\r\nContent-Length: {len}\r\nCache-Control: no-store\r\nX-Content-Type-Options: nosniff\r\nConnection: close\r\n\r\n",
        len = body.len()
    );
    stream.write_all(headers.as_bytes())?;
    if include_body {
        stream.write_all(body.as_bytes())?;
    }
    Ok(())
}
