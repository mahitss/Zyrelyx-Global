//! Process entrypoint. The evaluator stays in the library; this file only
//! checks invariants and, unless `--self-check` is set, serves health routes.
#![forbid(unsafe_code)]

use std::env;
use std::io::{Read, Write};
use std::net::{TcpListener, TcpStream};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::Duration;

/// Concurrent connection ceiling. Each accepted connection gets a thread, so a
/// stalled client must never block the accept loop or starve other callers.
const MAX_CONCURRENT_CONNECTIONS: usize = 64;

fn main() {
    if let Err(err) = suturehook_policy_engine::self_check() {
        eprintln!("self-check failed: {err}");
        std::process::exit(1);
    }

    if env::args().skip(1).any(|arg| arg == "--self-check") {
        println!("self-check ok");
        return;
    }

    let raw = env::var("POLICY_ENGINE_PORT")
        .or_else(|_| env::var("PORT"))
        .unwrap_or_else(|_| "8090".to_string());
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
    let active = Arc::new(AtomicUsize::new(0));
    for conn in listener.incoming() {
        match conn {
            Ok(stream) => {
                if active.load(Ordering::SeqCst) >= MAX_CONCURRENT_CONNECTIONS {
                    reject_overloaded(stream);
                    continue;
                }
                active.fetch_add(1, Ordering::SeqCst);
                let active = Arc::clone(&active);
                std::thread::spawn(move || {
                    if let Err(err) = handle(stream) {
                        eprintln!("client: {err}");
                    }
                    active.fetch_sub(1, Ordering::SeqCst);
                });
            }
            Err(err) => eprintln!("accept: {err}"),
        }
    }
    Ok(())
}

fn reject_overloaded(mut stream: TcpStream) {
    let _ = write_json(&mut stream, 503, true, r#"{"error":"overloaded"}"#);
}

fn handle(mut stream: TcpStream) -> std::io::Result<()> {
    stream.set_read_timeout(Some(Duration::from_secs(5)))?;
    stream.set_write_timeout(Some(Duration::from_secs(5)))?;
    let mut buf = Vec::new();
    let mut tmp = [0u8; 8192];
    let cap = suturehook_policy_engine::MAX_EVAL_BODY + 8192;
    loop {
        if buf.len() > cap {
            return write_json(&mut stream, 413, true, r#"{"error":"payload_too_large"}"#);
        }
        match stream.read(&mut tmp) {
            Ok(0) => break,
            Ok(n) => {
                buf.extend_from_slice(&tmp[..n]);
                if request_complete(&buf) {
                    break;
                }
            }
            Err(err)
                if err.kind() == std::io::ErrorKind::WouldBlock
                    || err.kind() == std::io::ErrorKind::TimedOut =>
            {
                break;
            }
            Err(err) => return Err(err),
        }
    }
    if buf.is_empty() {
        return Ok(());
    }
    let text = String::from_utf8_lossy(&buf);
    let (method, path, body) = match split_request(&text) {
        Some(parts) => parts,
        None => return write_json(&mut stream, 400, true, r#"{"error":"bad_request"}"#),
    };
    if body.len() > suturehook_policy_engine::MAX_EVAL_BODY {
        return write_json(&mut stream, 413, true, r#"{"error":"payload_too_large"}"#);
    }
    let (status, response) = suturehook_policy_engine::handle_http(method, path, body.as_bytes());
    write_json(&mut stream, status, method != "HEAD", &response)
}

fn request_complete(buf: &[u8]) -> bool {
    let Some(split) = buf.windows(4).position(|w| w == b"\r\n\r\n") else {
        return false;
    };
    let header = String::from_utf8_lossy(&buf[..split]);
    let length = header.lines().find_map(|line| {
        let (name, value) = line.split_once(':')?;
        if name.eq_ignore_ascii_case("content-length") {
            value.trim().parse::<usize>().ok()
        } else {
            None
        }
    });
    match length {
        Some(length) => buf.len() >= split + 4 + length,
        None => true,
    }
}

fn split_request(text: &str) -> Option<(&str, &str, &str)> {
    let (head, body) = text.split_once("\r\n\r\n")?;
    let mut lines = head.lines();
    let request = lines.next()?;
    let mut parts = request.split_whitespace();
    let method = parts.next()?;
    let raw_path = parts.next()?;
    let path = raw_path.split('?').next().unwrap_or(raw_path);
    if method.is_empty() || path.is_empty() {
        return None;
    }
    Some((method, path, body))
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
        413 => "Payload Too Large",
        503 => "Service Unavailable",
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
