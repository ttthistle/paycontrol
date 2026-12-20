import { useState } from 'react'
import type { FormEvent } from 'react'
import { FormError, useAction } from '../../components/forms'
import { api, ApiError } from '../../shared/api'
import type { User } from '../../shared/api'

export function AuthForm({ signedIn }: { signedIn: (user: User) => void }) {
  const [register, setRegister] = useState(true)
  const { busy, error, run, clearError } = useAction()

  function chooseMode(createAccount: boolean) {
    setRegister(createAccount)
    clearError()
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    void run(async () => {
      const email = String(form.get('email')).trim()
      const password = String(form.get('password'))
      const confirmation = String(form.get('confirmation') ?? '')
      if (register && password !== confirmation) throw new Error('Пароли не совпадают')

      try {
        await api<User>(register ? '/auth/register' : '/auth/login', 'POST',
          register ? { email, password, password_confirmation: confirmation } : { email, password })
      } catch (problem) {
        if (register && problem instanceof ApiError && problem.status === 409) setRegister(false)
        throw problem
      }

      // Проверяем, сохранил ли браузер сессию, прежде чем открывать аккаунт.
      try {
        signedIn(await api<User>('/me'))
      } catch (problem) {
        if (problem instanceof ApiError && problem.status === 401) {
          setRegister(false)
          throw new Error('Браузер не сохранил вход. Откройте PayControl по его основному адресу и попробуйте войти снова.')
        }
        throw problem
      }
    })
  }

  return <form className="form entry-form" onSubmit={submit}>
    <div className="tabs auth-tabs" role="group" aria-label="Доступ к аккаунту">
      <button type="button" className={register ? 'selected' : ''} aria-pressed={register} onClick={() => chooseMode(true)} disabled={busy}>Регистрация</button>
      <button type="button" className={register ? '' : 'selected'} aria-pressed={!register} onClick={() => chooseMode(false)} disabled={busy}>Вход</button>
    </div>
    <h1>{register ? 'Создать аккаунт' : 'Войти в PayControl'}</h1>
    <label>Электронная почта<input type="email" name="email" autoComplete="email" placeholder="you@example.com" required maxLength={254} /></label>
    <label>Пароль<input key={register ? 'new-password' : 'current-password'} type="password" name="password" autoComplete={register ? 'new-password' : 'current-password'}
      placeholder={register ? 'Не меньше 8 символов' : undefined} required minLength={register ? 8 : undefined} maxLength={72} /></label>
    {register && <label>Подтвердите пароль<input type="password" name="confirmation" autoComplete="new-password" required maxLength={72} /></label>}
    <FormError message={error} />
    <button className="button primary" disabled={busy}>{busy ? 'Выполняется…' : register ? 'Создать аккаунт' : 'Войти'}</button>
  </form>
}

export function ProfileForm({ user, saved }: { user: User; saved: (user: User) => void }) {
  const { busy, error, run } = useAction()

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    void run(async () => {
      const updated = await api<User>('/me', 'PATCH', {
        display_name: String(form.get('name')).trim(),
      })
      saved(updated)
    })
  }

  return <form className="form panel profile-form" onSubmit={submit}>
    <label>Электронная почта<input type="email" value={user.email} readOnly /></label>
    <label>Имя<input name="name" defaultValue={user.display_name} placeholder="Как к вам обращаться" maxLength={120} /></label>
    <FormError message={error} />
    <div className="form-actions"><button className="button primary" disabled={busy}>{busy ? 'Сохранение…' : 'Сохранить профиль'}</button></div>
  </form>
}
