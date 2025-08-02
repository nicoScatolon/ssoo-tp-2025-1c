package main

import (
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/kernel/utils"
)

func main() {
	// Verificar que se haya pasado el nombre del config como argumento
	if len(os.Args) < 4 {
		log.Fatalln("Debe indicar un archivo Config. Opciones: (cp/mp-lp/swap/cache/tlb/estabilidad)")
	}
	nombreConfig := os.Args[3]

	// IO
	http.HandleFunc("/registrar-io", utils.RecibirHandshakeIo)
	http.HandleFunc("/respuesta-io", utils.RespuestaIO)

	// CPU
	http.HandleFunc("/handshake-cpu", utils.RecibirHandshakeCPU)
	http.HandleFunc("/resultado-cpu", utils.HandlerDeRespuestaCPU)

	utils.IniciarServidor(nombreConfig)

}
