import { createServer, type AddressInfo, type Socket } from 'node:net'

// Deliberately accept only loopback clients. Test commands on the wire as well
// as the final saved configuration so an echoed command cannot pass as a backup.
export async function startSwitch(port = 0) {
  const sockets = new Set<Socket>()
  const state = {
    config: 'hostname branch-one\r\npassword fixture-secret',
    backups: 0,
    commands: [] as string[],
  }
  const server = createServer((socket) => {
    sockets.add(socket)
    socket.on('close', () => sockets.delete(socket))
    socket.on('error', () => socket.destroy())
    socket.setEncoding('utf8')
    socket.write('Username: ')
    let stage = 0
    let buffer = ''
    socket.on('data', (chunk) => {
      buffer += chunk
      while (buffer.includes('\n')) {
        const i = buffer.indexOf('\n')
        const line = buffer.slice(0, i).trim()
        buffer = buffer.slice(i + 1)
        if (stage === 0 && line === 'test-user') {
          stage++
          socket.write('Password: ')
          continue
        }
        if (stage === 1 && line === 'test-pass') {
          stage++
          socket.write('\r\nrouter#')
          continue
        }
        if (stage !== 2) {
          socket.end()
          return
        }
        state.commands.push(line)
        if (line === 'show running-config') {
          state.backups++
          socket.write(line + '\r\n' + state.config + '\r\nrouter#')
        } else if (line === 'exit') {
          socket.end()
          return
        } else if (line === 'terminal length 0' || line === 'terminal width 0')
          socket.write(line + '\r\nrouter#')
        else socket.end()
      }
    })
  })
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject)
    server.listen(port, '127.0.0.1', resolve)
  })
  return {
    state,
    port: (server.address() as AddressInfo).port,
    close: async () => {
      for (const socket of sockets) socket.destroy()
      await new Promise<void>((resolve) => server.close(() => resolve()))
    },
  }
}
