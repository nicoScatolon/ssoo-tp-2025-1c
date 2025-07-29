package main

import (
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime/pprof"
	"syscall"

	"github.com/sisoputnfrba/tp-golang/kernel/utils"
)

func main() {

	// Crear archivo del perfil
	f, err := os.Create("cpu.prof")
	if err != nil {
		log.Println("could not create CPU profile:", err)
		return
	}
	pprof.StartCPUProfile(f)

	// Capturar señal de interrupción para detener el profiling
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-c
		log.Println("Señal recibida, deteniendo CPU profile...")
		pprof.StopCPUProfile()
		f.Close()
		os.Exit(0) // Salir limpio
	}()

	// IO
	http.HandleFunc("/registrar-io", utils.RecibirHandshakeIo)
	http.HandleFunc("/respuesta-io", utils.RespuestaIO)

	// CPU
	http.HandleFunc("/handshake-cpu", utils.RecibirHandshakeCPU)
	http.HandleFunc("/resultado-cpu", utils.HandlerDeRespuestaCPU)

	utils.IniciarServidor()

}
