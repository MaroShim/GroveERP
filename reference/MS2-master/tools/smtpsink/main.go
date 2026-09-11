package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"strings"
)

func main() {
	port := "1025"
	l, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen on port %s: %v", port, err)
	}
	fmt.Printf("SMTP Sink listening on port %s\n", port)

	for {
		conn, err := l.Accept()
		if err != nil {
			log.Printf("Error accepting connection: %v", err)
			continue
		}
		go handleConnection(conn)
	}
}

func handleConnection(c net.Conn) {
	defer c.Close()
	reader := bufio.NewReader(c)
	writer := bufio.NewWriter(c)

	// Greet
	write(writer, "220 localhost SMTP Sink Ready")

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		cmd := strings.ToUpper(strings.Fields(line)[0])

		fmt.Printf("[SMTP] > %s\n", line)

		switch cmd {
		case "HELO", "EHLO":
			write(writer, "250-localhost")
			write(writer, "250 AUTH PLAIN")
		case "AUTH":
			write(writer, "235 2.7.0 Authentication successful")
		case "MAIL":
			write(writer, "250 2.1.0 Ok")
		case "RCPT":
			write(writer, "250 2.1.5 Ok")
		case "DATA":
			write(writer, "354 End data with <CR><LF>.<CR><LF>")
			// Read data mode
			for {
				dataLine, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				fmt.Print("[DATA] " + dataLine)
				if strings.TrimSpace(dataLine) == "." {
					break
				}
			}
			write(writer, "250 2.0.0 Ok: queued")
		case "QUIT":
			write(writer, "221 2.0.0 Bye")
			return
		default:
			write(writer, "500 5.5.1 Command not recognized")
		}
	}
}

func write(w *bufio.Writer, msg string) {
	fmt.Printf("[SMTP] < %s\n", msg)
	w.WriteString(msg + "\r\n")
	w.Flush()
}


