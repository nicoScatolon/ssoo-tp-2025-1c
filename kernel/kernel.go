package main

import (
	"net/http"

	"github.com/sisoputnfrba/tp-golang/kernel/utils"
)

func main() {

	// IO
	http.HandleFunc("/registrar-io", utils.RecibirHandshakeIo)
	http.HandleFunc("/respuesta-io", utils.RespuestaIO)

	// CPU
	http.HandleFunc("/handshake-cpu", utils.RecibirHandshakeCPU)
	http.HandleFunc("/resultado-cpu", utils.HandlerDeRespuestaCPU)

	utils.IniciarServidor()
	select {}

}
