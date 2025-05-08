package main

import (
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

var config *globals.Config

func main() {
	utils.IniciarConfiguracionCPU()
	puerto := config.PuertoCPU
	
	// Verificar que se haya pasado el identificador como argumento
	if len(os.Args) < 2 {
		log.Fatalln("Debe indicar un Identificador CPU.")
	}
	identificadorCPU := os.Args[1]

	log.Println("IO iniciado")

	mux := http.NewServeMux()
	
	http.HandleFunc("/dispatch", utils.HandleDispatch)
	
	
	utils.RealizarHandshake(identificadorCPU)
	
	connectionUtils.LevantarServidorHTTP("CPU",puerto, mux)	
}
